package middleware

import (
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const aggregateRetryKey = "gateway.aggregate_retry"

type aggregateRetry struct {
	request *http.Request
	body    []byte
	keys    map[string]any
	headers http.Header
	ids     []int64
	next    bool
}

// Register only replayable generation routes. The private router shares the
// actual auth, subscription, policy and dispatch handlers from the public route.
// Body limits, request ID, logging and endpoint normalization run once.
func AggregatePOST(group *gin.RouterGroup) func(string, gin.HandlerFunc) {
	replay := gin.New()
	paths := map[string]bool{}
	group.Use(func(c *gin.Context) {
		if c.Request.Method != http.MethodPost || !paths[c.FullPath()] {
			c.Next()
			return
		}
		c.Set(aggregateRetryKey, true)
		c.Next()
		state, _ := c.Get(aggregateRetryKey)
		plan, ok := state.(*aggregateRetry)
		if !ok {
			return
		}
		for plan.next && plan.request.Context().Err() == nil && !c.Writer.Written() {
			plan.next = false
			headers := c.Writer.Header()
			clear(headers)
			maps.Copy(headers, plan.headers)
			req := plan.request.Clone(plan.request.Context())
			requestmodel.ResetRequestBody(req, plan.body)
			replay.ServeHTTP(&aggregateAttempt{ResponseWriter: c.Writer, plan: plan, outer: c}, req)
		}
		c.Set(aggregateRetryKey, nil)
	})
	first := len(group.Handlers)
	replay.Use(func(c *gin.Context) {
		// Gin's outer writer owns stream flushing and the only response to the client.
		attempt := c.Writer.(interface{ Unwrap() http.ResponseWriter }).Unwrap().(*aggregateAttempt)
		c.Writer = attempt.ResponseWriter
		c.Keys = maps.Clone(attempt.plan.keys)
		c.Set(aggregateRetryKey, attempt.plan)
		c.Next()
		attempt.outer.Keys = c.Keys
		attempt.outer.Request = c.Request
	})
	return func(path string, handler gin.HandlerFunc) {
		group.POST(path, handler)
		full := group.BasePath() + path
		if group.BasePath() == "/" {
			full = path
		}
		paths[full] = true
		chain := slices.Clone(group.Handlers[first:])
		replay.POST(full, append(chain, handler)...)
	}
}

// Inner Gin automatically writes a 200 header on return, even when switching
// groups. Only the outer writer may commit the response.
type aggregateAttempt struct {
	gin.ResponseWriter
	plan  *aggregateRetry
	outer *gin.Context
}

func (*aggregateAttempt) WriteHeader(int) {}

func prepareAggregateRetry(c *gin.Context, key *service.APIKey, model string) bool {
	if len(key.AggregateFallbackIDs) == 0 || !c.GetBool(aggregateRetryKey) {
		return true
	}
	if action := c.Param("modelAction"); action != "" && !strings.HasSuffix(action, ":generateContent") && !strings.HasSuffix(action, ":streamGenerateContent") {
		return true
	}
	body, err := httputil.ReadRequestBodyWithPrealloc(c.Request)
	if err != nil {
		if !RejectRequestBodyReadError(c, "middleware.aggregate_retry", err) {
			AbortWithRequestBodyReadFailure(c, "middleware.aggregate_retry", err)
		}
		return false
	}
	requestmodel.ResetRequestBody(c.Request, body)
	if !service.ConversationReplayAllowed(c, body, model) || gjson.GetBytes(body, "previous_response_id").Exists() ||
		gjson.GetBytes(body, "cachedContent").Exists() || gjson.GetBytes(body, "cached_content").Exists() {
		return true
	}
	c.Set(aggregateRetryKey, &aggregateRetry{
		request: c.Request.Clone(c.Request.Context()), body: body,
		keys: maps.Clone(c.Keys), headers: c.Writer.Header().Clone(),
		ids: key.AggregateFallbackIDs,
	})
	return true
}

// Only called by the final account-selection / upstream-exhaustion paths.
// Never retry an arbitrary HTTP error, a client error or a committed response.
func RetryAggregateGroup(c *gin.Context, failure *service.UpstreamFailoverError) bool {
	if c == nil {
		return false
	}
	state, _ := c.Get(aggregateRetryKey)
	plan, ok := state.(*aggregateRetry)
	if !ok || len(plan.ids) == 0 || c.Writer.Written() || service.IsResponseCommitted(c) || c.Request.Context().Err() != nil {
		return false
	}
	if failure != nil {
		if (!failure.ShouldRetryNextAccount() && !failure.PoolExhausted) || failure.BoundUpstreamPassthrough || failure.Scope == service.GatewayFailureScopeRequest ||
			failure.Stage == service.GatewayFailureStageRequestCompatibility || failure.Cause != nil || failure.StreamFailedFrame != nil ||
			failure.StreamReadErrorCode != "" || failure.ConnectionResetBeforeOutput || failure.StatusCode == http.StatusGatewayTimeout ||
			(!failure.IsCredentialFailure() && failure.StatusCode != 429 && (failure.StatusCode < 500 || failure.StatusCode > 599)) {
			return false
		}
	}
	plan.next = true
	return true
}

func nextAggregateKey(c *gin.Context, key *service.APIKey) *service.APIKey {
	state, _ := c.Get(aggregateRetryKey)
	plan, ok := state.(*aggregateRetry)
	if !ok {
		return key
	}
	id := plan.ids[0]
	plan.ids = plan.ids[1:]
	if len(key.Aggregate.Protocols) > 0 || !slices.Contains(key.Aggregate.GroupIDs, id) {
		return nil
	}
	copy := *key
	config := *key.Aggregate
	config.GroupIDs = []int64{id}
	copy.Aggregate = &config
	return &copy
}
