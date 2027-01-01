package handler

import (
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAggregateModelsUnion(t *testing.T) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest("GET", "/v1/models", nil)
	groups := []*service.Group{
		{ModelAllowlist: service.GroupModelAllowlist{Enabled: true, Models: []string{"gpt-a", "shared"}}},
		{ModelAllowlist: service.GroupModelAllowlist{Enabled: true, Models: []string{"SHARED", "claude-a", "gemini-b"}}},
	}
	require.Equal(t, []string{"gpt-a", "shared", "claude-a", "gemini-b"}, new(GatewayHandler).aggregateModels(c, groups))

	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{AggregateGroups: groups})
	c.Params = gin.Params{{Key: "model", Value: "claude-a"}}
	new(GatewayHandler).Models(c)
	require.Equal(t, 200, rec.Code)
	require.Contains(t, rec.Body.String(), `"id":"claude-a"`)
	require.NotContains(t, rec.Body.String(), `"id":"gpt-a"`)
}
