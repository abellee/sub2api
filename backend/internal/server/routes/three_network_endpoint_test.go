package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestThreeNetworkEndpointStatusRequiresUserAuthentication(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	h := mcpRouteHandlers()
	h.Admin.ThreeNetworkOptimization = &admin.ThreeNetworkOptimizationHandler{}
	RegisterUserRoutes(router.Group("/api/v1"), h, middleware.JWTAuthMiddleware(func(c *gin.Context) {
		c.AbortWithStatus(http.StatusUnauthorized)
	}), middleware.AuditLogMiddleware(mcpRouteNext), nil, nil, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/user/three-network-optimization", nil))
	require.Equal(t, http.StatusUnauthorized, rec.Code)
	for _, route := range router.Routes() {
		if route.Path == "/api/v1/user/three-network-optimization" {
			require.Equal(t, http.MethodGet, route.Method)
		}
	}
}
