package middleware

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// Match registered routes, not substrings supplied by the client. In particular,
// uploads, task polling and billing requests must never acquire a fallback model.
func aggregateRoute(c *gin.Context) string {
	path := strings.TrimPrefix(c.FullPath(), "/antigravity")
	path = strings.TrimPrefix(path, "/backend-api/codex")
	path = strings.TrimPrefix(path, "/v1/")
	switch strings.TrimPrefix(path, "/") {
	case "chat/completions":
		return service.AggregateChat
	case "responses", "responses/*subpath":
		return service.AggregateResponses
	case "messages", "messages/count_tokens":
		return service.GroupProtocolAnthropic
	case "v1beta/models/*modelAction", "v1beta/interactions", "v1beta/cachedContents":
		if c.Request.Method == http.MethodPost {
			return service.GroupProtocolGoogle
		}
	}
	return ""
}

func resolveAggregateKey(c *gin.Context, svc *service.APIKeyService, key *service.APIKey) *service.APIKey {
	route := aggregateRoute(c)
	listing := c.Request.Method == http.MethodGet && (strings.HasSuffix(c.FullPath(), "/models") || strings.HasSuffix(c.FullPath(), "/models/:model"))
	model := groupModelAllowlistModelFromParams(c)
	reject := func(code int, message string) *service.APIKey {
		groupModelAllowlistErrorWriter(c)(c, code, message)
		c.Abort()
		return nil
	}
	if model == "" && !isStagedFilesUploadRoute(c) {
		switch c.Request.Method {
		case http.MethodPost, http.MethodPatch, http.MethodPut:
			models, ok := groupModelAllowlistModelsFromBody(c)
			if !ok {
				return nil
			}
			if len(models) > 0 {
				model = models[0]
			}
		}
		if model == "" && strings.Contains(c.FullPath(), "/realtime") {
			model = strings.TrimSpace(c.Query("model"))
		}
	}
	key = nextAggregateKey(c, key)
	if key == nil {
		return reject(http.StatusNotFound, service.ErrAggregateModel.Error())
	}
	resolved, fallback, err := svc.ResolveAggregate(c.Request.Context(), key, groupRequestProtocol(c), route, model, listing)
	if errors.Is(err, service.ErrAggregateModel) {
		MarkIngressRejected(c, IngressRejectModelNotAllowed)
		service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalModelConfiguration)
		return reject(http.StatusNotFound, err.Error())
	}
	if err != nil {
		RecordGatewayTrialCause(c, err)
		return reject(http.StatusServiceUnavailable, "Unable to load aggregate groups")
	}
	if fallback != "" && !rewriteAggregateModel(c, fallback) {
		return reject(http.StatusBadRequest, "Invalid model request")
	}
	if !prepareAggregateRetry(c, resolved, model) {
		return nil
	}
	return resolved
}

func rewriteAggregateModel(c *gin.Context, model string) bool {
	if action := c.Param("modelAction"); action != "" {
		sep := strings.LastIndexByte(action, ':')
		model = strings.TrimPrefix(model, "models/")
		if sep < 0 || !service.IsSafeGeminiModelPathSegment(model) {
			return false
		}
		for i := range c.Params {
			if c.Params[i].Key == "modelAction" {
				c.Params[i].Value = "/" + model + action[sep:]
				c.Request.URL.Path = strings.TrimSuffix(c.Request.URL.Path, action) + c.Params[i].Value
				c.Request.URL.RawPath = ""
				return true
			}
		}
		return false
	}
	body, err := httputil.ReadRequestBodyWithPrealloc(c.Request)
	if err != nil || !gjson.ValidBytes(body) {
		return false
	}
	if _, conflict := requestmodel.ConflictingField(c.GetHeader("Content-Type"), body); conflict {
		return false
	}
	_, path := requestmodel.JSONModelPathForRoute(c.FullPath(), body)
	if path == "" {
		return false
	}
	updated, err := sjson.SetBytes(body, path, model)
	if err != nil {
		return false
	}
	requestmodel.ResetRequestBody(c.Request, updated)
	return true
}
