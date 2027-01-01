package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAggregateGroupModelProvidersOptIn(t *testing.T) {
	h := handler.NewAPIKeyHandler(service.NewAPIKeyService(nil, mcpModelUserRepo{}, mcpModelGroupRepo{}, mcpModelSubRepo{}, nil, nil, nil))
	router := gin.New()
	router.GET("/groups/:id/models", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
		h.GetGroupModels(c)
	})
	for _, query := range []string{"", "?include_providers=true"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/groups/1/models"+query, nil))
		require.Equal(t, 200, w.Code)
		data := gjson.Get(w.Body.String(), "data")
		require.Equal(t, query != "", data.Get("providers").Exists())
		if query != "" {
			require.True(t, data.Get("providers.Custom-v2").Exists())
			require.False(t, data.Get("providers.gpt-*-fast").Exists())
		}
	}
}
