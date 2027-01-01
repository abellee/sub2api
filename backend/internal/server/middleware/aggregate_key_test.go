//go:build unit

package middleware

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type aggregateAuthGroups struct {
	service.GroupRepository
	groups []service.Group
}

func (r *aggregateAuthGroups) ListActive(context.Context) ([]service.Group, error) {
	return r.groups, nil
}

func TestAggregateKeyGateway(t *testing.T) {
	gin.SetMode(gin.TestMode)
	group := func(id int64, platform string, rate float64, models ...string) service.Group {
		return service.Group{ID: id, Platform: platform, RateMultiplier: rate, Hydrated: true, Status: service.StatusActive, ModelAllowlist: service.GroupModelAllowlist{Enabled: true, Models: models}}
	}
	repo := &aggregateAuthGroups{groups: []service.Group{group(10, "openai", 0.1, "gpt-a", "gpt-alt"), group(20, "openai", 0.25, "gpt-b"), group(30, "gemini", 0.5, "gemini-pro"), group(40, "anthropic", 0.8, "claude-a")}}
	key := &service.APIKey{ID: 7, UserID: 2, GroupID: &repo.groups[0].ID, Group: &repo.groups[0], Key: "local-test", Status: service.StatusActive, User: &service.User{ID: 2, Status: service.StatusActive, Balance: 100}, Aggregate: &service.AggregateKeyConfig{GroupIDs: []int64{10, 20, 30, 40}, Strategy: "available", Protocols: map[string]domain.AggregateRoute{
		service.AggregateChat: {GroupID: 10, DefaultModel: "gpt-a"}, service.AggregateResponses: {GroupID: 20, DefaultModel: "gpt-b"}, "google": {GroupID: 30, DefaultModel: "gemini-pro"}, "anthropic": {GroupID: 40, DefaultModel: "claude-a"},
	}}}
	cfg := &config.Config{}
	svc := service.NewAPIKeyService(&stubApiKeyRepo{getByKey: func(context.Context, string) (*service.APIKey, error) { copy := *key; return &copy, nil }}, nil, repo, nil, nil, nil, cfg)
	router := gin.New()
	handle := func(c *gin.Context) {
		k, _ := GetAPIKeyFromContext(c)
		g := c.Request.Context().Value(ctxkey.Group).(*service.Group)
		body, _ := io.ReadAll(c.Request.Body)
		c.JSON(200, gin.H{"key": k.ID, "group": *k.GroupID, "rate": g.RateMultiplier, "model": gjson.GetBytes(body, "model").String(), "action": c.Param("modelAction"), "path": c.Request.URL.Path, "extra": gjson.GetBytes(body, "extra").Int()})
	}
	for _, path := range []string{"/v1/chat/completions", "/v1/responses", "/backend-api/codex/responses", "/v1/messages", "/v1beta/models/*modelAction"} {
		auth := gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg))
		if strings.HasPrefix(path, "/v1beta") {
			auth = APIKeyAuthGoogle(svc, cfg)
		}
		router.POST(path, auth, RequireGroupProtocol(), GroupModelAllowlist(), handle)
	}
	router.GET("/v1/models/:model", gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)), GroupModelAllowlist(), func(c *gin.Context) {
		k, _ := GetAPIKeyFromContext(c)
		require.Len(t, k.AggregateGroups, 1)
		require.Equal(t, int64(40), k.AggregateGroups[0].ID)
		c.Status(200)
	})
	for id, status := range map[string]int{"claude-a": 200, "missing": 404} {
		req := httptest.NewRequest(http.MethodGet, "/v1/models/"+id, nil)
		req.Header.Set("Authorization", "Bearer local-test")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
	}
	for _, tc := range []struct {
		path, model, want string
		id                int64
		rate              float64
	}{
		{"/v1/chat/completions", "gpt-alt", "gpt-alt", 10, 0.1},
		{"/v1/chat/completions", "missing", "gpt-a", 10, 0.1},
		{"/v1/responses", "missing", "gpt-b", 20, 0.25},
		{"/backend-api/codex/responses", "missing", "gpt-b", 20, 0.25},
		{"/v1/messages", "missing", "claude-a", 40, 0.8},
		{"/v1beta/models/missing:generateContent", "", "gemini-pro", 30, 0.5},
	} {
		t.Run(tc.path+"-"+tc.model, func(t *testing.T) {
			body := "{\"model\":\"" + tc.model + "\",\"extra\":42}"
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer local-test")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			require.Equal(t, 200, w.Code, w.Body.String())
			response := gjson.Parse(w.Body.String())
			require.Equal(t, int64(7), response.Get("key").Int())
			require.Equal(t, tc.id, response.Get("group").Int())
			require.Equal(t, tc.rate, response.Get("rate").Float())
			require.Equal(t, int64(42), response.Get("extra").Int())
			if tc.model == "" {
				require.Equal(t, "/"+tc.want+":generateContent", response.Get("action").String())
				require.Equal(t, "/v1beta/models/"+tc.want+":generateContent", response.Get("path").String())
			} else {
				require.Equal(t, tc.want, response.Get("model").String())
			}
		})
	}
}
func TestAggregateGroupRetry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name, path, strategy, body string
		want                       []int64
		status                     int
	}{
		{"capacity then upstream", "/v1/chat/completions", "rate", "", []int64{20, 30, 10}, 201},
		{"responses", "/responses", "available", "", []int64{10, 20}, 201},
		{"codex", "/backend-api/codex/responses", "speed", "", []int64{10, 20}, 201},
		{"all exhausted", "/v1/messages", "rate", "", []int64{20, 30, 10}, 503},
		{"gemini", "/v1beta/models/shared:generateContent", "available", `{"contents":[]}`, []int64{10, 20}, 201},
		{"no replay after output", "/v1/responses", "rate", "", []int64{20}, 200},
		{"client error", "/v1/chat/completions", "available", "", []int64{10}, 400},
		{"ambiguous timeout", "/v1/chat/completions", "available", "", []int64{10}, 504},
		{"pool exhausted", "/v1/messages", "rate", "", []int64{20, 30}, 201},
		{"deny on retry", "/backend-api/codex/responses", "rate", "", []int64{20}, 404},
		{"stop", "/v1/messages", "rate", "", []int64{20}, 503},
		{"pinned", "/v1/responses", "rate", "", []int64{30}, 503},
		{"bound", "/v1/responses", "rate", `{"model":"shared","previous_response_id":"resp_x"}`, []int64{20}, 503},
		{"media", "/v1/responses", "rate", `{"model":"shared","tools":[{"type":"image_generation"}]}`, []int64{20}, 503},
		{"revoked", "/v1/chat/completions", "available", "", []int64{10}, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			group := func(id int64, rate float64) service.Group {
				return service.Group{ID: id, Platform: service.PlatformOpenAI, Status: service.StatusActive, Hydrated: true, ActiveAccountCount: 1, RateMultiplier: rate, ModelAllowlist: service.GroupModelAllowlist{Enabled: true, Models: []string{"shared"}}}
			}
			repo := &aggregateAuthGroups{groups: []service.Group{group(10, 0.5), group(20, 0.1), group(30, 0.2)}}
			key := service.APIKey{ID: 7, UserID: 2, User: &service.User{ID: 2, Status: service.StatusActive, Balance: 100}, GroupID: &repo.groups[0].ID, Group: &repo.groups[0], Status: service.StatusActive, Key: "local-test", Aggregate: &service.AggregateKeyConfig{Strategy: tc.strategy, GroupIDs: []int64{10, 20, 30}}}
			if tc.name == "pinned" {
				key.Aggregate.Protocols = map[string]domain.AggregateRoute{service.AggregateResponses: {GroupID: 30, DefaultModel: "shared"}}
			}
			cfg := &config.Config{}
			svc := service.NewAPIKeyService(&stubApiKeyRepo{getByKey: func(context.Context, string) (*service.APIKey, error) { copy := key; return &copy, nil }}, nil, repo, nil, nil, nil, cfg)
			router := gin.New()
			var seen []int64
			var finalGroup int64
			var outerCalls int
			router.Use(func(c *gin.Context) {
				outerCalls++
				c.Set("trace", "original")
				c.Next()
				if k, ok := GetAPIKeyFromContext(c); ok {
					finalGroup = *k.GroupID
				}
			})
			prefix, path := "", tc.path
			for _, p := range []string{"/v1beta", "/v1", "/backend-api/codex"} {
				if strings.HasPrefix(path, p+"/") {
					prefix = p
					path = strings.TrimPrefix(path, p)
					break
				}
			}
			auth := gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg))
			if prefix == "/v1beta" {
				path = "/models/*modelAction"
				auth = APIKeyAuthGoogle(svc, cfg)
			}
			g := router.Group(prefix)
			post := AggregatePOST(g)
			g.Use(auth, RequireGroupProtocol(), func(c *gin.Context) {
				if tc.name == "deny on retry" && len(seen) > 0 {
					requestmodel.ResetRequestBody(c.Request, []byte(`{"model":"blocked"}`))
				}
				c.Next()
			}, GroupModelAllowlist(), RejectConflictingRequestFields())
			body := tc.body
			if body == "" {
				body = `{"model":"shared","extra":42}`
			}
			post(path, func(c *gin.Context) {
				k, _ := GetAPIKeyFromContext(c)
				id := *k.GroupID
				seen = append(seen, id)
				require.Equal(t, "original", c.GetString("trace"))
				require.Empty(t, c.Writer.Header().Get("Retry-After"))
				require.Equal(t, id, c.Request.Context().Value(ctxkey.Group).(*service.Group).ID)
				require.Equal(t, repo.groups[id/10-1].RateMultiplier, k.Group.RateMultiplier)
				require.Equal(t, tc.path, c.Request.URL.Path)
				data, err := io.ReadAll(c.Request.Body)
				require.NoError(t, err)
				require.Equal(t, body, string(data))
				if tc.status == 201 && len(seen) == len(tc.want) {
					c.String(201, "accepted")
					return
				}
				failure := &service.UpstreamFailoverError{StatusCode: 503}
				switch tc.name {
				case "capacity then upstream":
					if len(seen) == 1 {
						failure = nil
					}
				case "no replay after output":
					c.String(200, "sent")
				case "client error":
					failure.StatusCode = 400
				case "ambiguous timeout":
					failure.StatusCode = 504
					failure.Cause = context.DeadlineExceeded
				case "stop", "pool exhausted":
					failure.NextAccountAction = service.NextAccountStop
					failure.PoolExhausted = tc.name == "pool exhausted"
				case "revoked":
					repo.groups[1].IsExclusive = true
				}
				if RetryAggregateGroup(c, failure) {
					c.Set("trace", "discard")
					c.Header("Retry-After", "15")
					c.Request.Header.Set("Content-Type", "changed")
					return
				}
				if !c.Writer.Written() {
					c.String(failure.StatusCode, "final")
				}
			})
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer local-test")
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			require.Equal(t, tc.want, seen, w.Body.String())
			require.Equal(t, tc.status, w.Code, w.Body.String())
			require.Equal(t, 1, outerCalls)
			if tc.status == 201 {
				require.Equal(t, "accepted", w.Body.String())
				require.Equal(t, seen[len(seen)-1], finalGroup)
			}
			require.Equal(t, int64(10), *key.GroupID)
		})
	}
}
