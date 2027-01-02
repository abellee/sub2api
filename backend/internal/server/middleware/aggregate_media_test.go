//go:build unit

package middleware

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAggregateMediaGateway(t *testing.T) {
	gin.SetMode(gin.TestMode)
	group := func(id int64, platform string, rate float64, models ...string) service.Group {
		return service.Group{ID: id, Platform: platform, RateMultiplier: rate, Hydrated: true, Status: service.StatusActive, ActiveAccountCount: 1, AllowImageGeneration: true, ModelAllowlist: service.GroupModelAllowlist{Enabled: true, Models: models}}
	}
	repo := &aggregateAuthGroups{groups: []service.Group{
		group(10, "openai", 0.01, "chat", "image", "video"),
		group(20, "openai", 0.2, "image", "seedance"),
		group(30, "grok", 0.3, "video", "image"),
		group(40, "openai", 0.4, "relay-video"),
		group(50, "gemini", 0.5, "gemini-pro"),
	}}
	repo.groups[0].AllowImageGeneration = false
	repo.groups[4].RequiredProtocol = service.GroupProtocolGoogle
	key := service.APIKey{ID: 7, UserID: 2, User: &service.User{ID: 2, Status: service.StatusActive, Balance: 100}, GroupID: &repo.groups[0].ID, Group: &repo.groups[0], Status: service.StatusActive, Key: "local-test",
		Aggregate: &service.AggregateKeyConfig{GroupIDs: []int64{10, 20, 30, 40, 50}, Strategy: "rate", Protocols: map[string]domain.AggregateRoute{
			service.AggregateChat: {GroupID: 10, DefaultModel: "chat"}, service.AggregateResponses: {GroupID: 10, DefaultModel: "chat"}, service.GroupProtocolGoogle: {GroupID: 50, DefaultModel: "gemini-pro"},
		}}}
	cfg := &config.Config{}
	svc := service.NewAPIKeyService(&stubApiKeyRepo{getByKey: func(context.Context, string) (*service.APIKey, error) { k := key; return &k, nil }}, nil, repo, nil, nil, nil, cfg)
	svc.SetAggregateMediaBinding(func(id int64) service.AggregateMediaBinding {
		return service.AggregateMediaBinding{Enabled: id == 40, Video: true}
	})
	r := gin.New()
	r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)), RequireGroupProtocol(), GroupModelAllowlist())
	handle := func(c *gin.Context) {
		k, _ := GetAPIKeyFromContext(c)
		g := c.Request.Context().Value(ctxkey.Group).(*service.Group)
		require.Equal(t, *k.GroupID, g.ID)
		require.Empty(t, k.AggregateFallbackIDs)
		body, _ := io.ReadAll(c.Request.Body)
		c.JSON(200, gin.H{"group": g.ID, "account": k.AggregateVideoAccountID, "body": string(body)})
	}
	for _, path := range []string{"/v1/images/generations", "/images/generations/async", "/v1/images/edits", "/images/edits/async", "/v1/videos", "/videos/generations", "/v1/videos/edits", "/videos/extensions", "/api/v3/contents/generations/tasks", "/media/*path"} {
		r.POST(path, handle)
	}
	for _, path := range []string{"/v1/videos/:request_id", "/videos/:request_id/content", "/v1/videos/generations/:request_id", "/videos/edits/:request_id/content", "/v1/videos/extensions/:request_id", "/v1/images/tasks/:task_id", "/api/v3/contents/generations/tasks/:task_id"} {
		r.GET(path, handle)
	}
	r.DELETE("/v3/contents/generations/tasks/:task_id", handle)
	request := func(method, path, body, content string, status int, group, account int64) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer local-test")
		req.Header.Set("Content-Type", content)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, "%s %s %s", method, path, w.Body.String())
		if status == 200 {
			data := gjson.Parse(w.Body.String())
			require.Equal(t, group, data.Get("group").Int(), path)
			require.Equal(t, account, data.Get("account").Int(), path)
			require.Equal(t, body, data.Get("body").String())
		}
	}
	for _, tc := range []struct {
		path, model string
		group       int64
	}{
		{"/v1/images/generations", "image", 20},
		{"/images/generations/async", "image", 20},
		{"/images/edits/async", "image", 20},
		{"/v1/videos", "video", 30},
		{"/videos/generations", "video", 30},
		{"/v1/videos/edits", "video", 30},
		{"/videos/extensions", "video", 30},
		{"/api/v3/contents/generations/tasks", "seedance", 20},
		{"/media/create", "relay-video", 40},
		{"/v1/videos", "relay-video", 40},
	} {
		request(http.MethodPost, tc.path, `{"model":"`+tc.model+`"}`, "application/json", http.StatusOK, tc.group, 0)
	}
	request("POST", "/v1/images/edits", "--test\r\nContent-Disposition: form-data; name=\"model\"\r\n\r\nimage\r\n--test--\r\n", "multipart/form-data; boundary=test", 200, 20, 0)
	request("POST", "/v1/images/generations", `{"model":"unknown"}`, "application/json", 404, 0, 0)
	request("POST", "/v1/videos", `{"model":"chat"}`, "application/json", 404, 0, 0)
	request("GET", "/v1/videos/mtask_example", "", "", 200, 10, 0)
	key.Aggregate.GroupIDs = []int64{50}
	request("GET", "/v1/images/tasks/mtask_example", "", "", 200, 50, 0)
	key.Aggregate.GroupIDs = []int64{10, 20, 30, 40, 50}

	// The real create and lookup paths must agree on the same Redis keys.
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	cache := repository.NewGatewayCache(client)
	gateway := service.NewOpenAIGatewayService(nil, nil, nil, nil, nil, nil, cache, cfg, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	svc.SetAggregateGateways(&service.GatewayService{}, gateway)
	bind := func(gid, id int64, task string, account int64) {
		require.NoError(t, gateway.BindGrokMediaVideoRequestAccount(context.Background(), &gid, task, 2, id, account))
	}
	bind(30, 7, "job", 81)
	bind(20, 7, service.SeedanceTaskKey("job"), 82)
	bind(10, 8, "job", 83)
	for _, path := range []string{"/v1/videos/job", "/videos/job/content", "/v1/videos/generations/job", "/videos/edits/job/content", "/v1/videos/extensions/job"} {
		request("GET", path, "", "", 200, 30, 81)
	}
	request("GET", "/api/v3/contents/generations/tasks/job", "", "", 200, 20, 82)
	request("DELETE", "/v3/contents/generations/tasks/job", "", "", 200, 20, 82)
	require.Equal(t, int64(10), *key.GroupID)
	require.Zero(t, key.AggregateVideoAccountID)
	key.GroupID = &repo.groups[1].ID
	key.Group = &repo.groups[1]
	request("GET", "/v1/videos/job", "", "", 200, 30, 81)
	request("GET", "/v1/videos/missing", "", "", 404, 0, 0)
	key.Aggregate.GroupIDs = []int64{10, 20}
	request("GET", "/v1/videos/job", "", "", 404, 0, 0)
	key.Aggregate.GroupIDs = []int64{10, 20, 30, 40}
	repo.groups[2].IsExclusive = true
	request("GET", "/v1/videos/job", "", "", 404, 0, 0)
	repo.groups[2].IsExclusive = false
	bind(40, 7, service.SeedanceTaskKey("job"), 84)
	request("DELETE", "/v3/contents/generations/tasks/job", "", "", 404, 0, 0)
	mr.FastForward(365 * 24 * time.Hour)
	request("GET", "/v1/videos/job", "", "", 404, 0, 0)
}
