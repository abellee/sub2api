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
	case "images/generations", "images/edits", "images/generations/async", "images/edits/async":
		return service.AggregateImages
	case "videos", "videos/generations", "videos/edits", "videos/extensions":
		return service.AggregateVideos
	case "contents/generations/tasks", "api/v3/contents/generations/tasks", "v3/contents/generations/tasks":
		return service.AggregateSeedance
	case "media/*path":
		if c.Request.Method == http.MethodPost {
			return service.AggregateMediaRelay
		}
	case "v1beta/models/*modelAction", "v1beta/interactions", "v1beta/cachedContents":
		if c.Request.Method == http.MethodPost {
			return service.GroupProtocolGoogle
		}
	}
	return ""
}

// Media relay task IDs already carry their own user/key ownership in mediad.
// Native video providers instead keep the owner account under the creation group.
func aggregateVideoTask(c *gin.Context) string {
	path := strings.TrimPrefix(strings.TrimPrefix(c.FullPath(), "/v1/"), "/")
	switch path {
	case "contents/generations/tasks/:task_id", "api/v3/contents/generations/tasks/:task_id", "v3/contents/generations/tasks/:task_id":
		return service.SeedanceTaskKey(c.Param("task_id"))
	case "videos/:request_id", "videos/:request_id/content",
		"videos/generations/:request_id", "videos/generations/:request_id/content",
		"videos/edits/:request_id", "videos/edits/:request_id/content",
		"videos/extensions/:request_id", "videos/extensions/:request_id/content":
		id := strings.TrimSpace(c.Param("request_id"))
		if !strings.HasPrefix(id, "mtask_") && !strings.HasPrefix(id, "seedance:") {
			return id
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
	var body []byte
	contentType := c.GetHeader("Content-Type")
	if (model == "" || route == service.GroupProtocolGoogle) && !isStagedFilesUploadRoute(c) {
		switch c.Request.Method {
		case http.MethodPost, http.MethodPatch, http.MethodPut:
			var ok bool
			body, ok = groupModelAllowlistBody(c)
			if !ok {
				return nil
			}
			if model == "" {
				if models := requestmodel.FromBodyCandidates(c.FullPath(), contentType, body); len(models) > 0 {
					model = models[0]
				}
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
	var resolved *service.APIKey
	var fallback string
	var err error
	if task := aggregateVideoTask(c); task != "" {
		resolved, err = svc.ResolveAggregateVideoTask(c.Request.Context(), key, task)
		if errors.Is(err, service.ErrStickySessionNotFound) {
			return reject(http.StatusNotFound, "Video request not found")
		}
	} else {
		resolved, fallback, err = svc.ResolveAggregateRequest(c.Request.Context(), key, keyRequestProtocol(c, key), route, model, listing, contentType, body)
	}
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
