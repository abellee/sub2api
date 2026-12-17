package routes

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type frontendTestSettings struct{ enabled bool }

func TestFrontendMCPAuthorizationPolicy(t *testing.T) {
	r := gin.New()
	r.Use(middleware.SecurityHeaders(config.CSPConfig{Enabled: true}, nil))
	RegisterFrontendRoutes(r, nil)
	for _, path := range []string{"/oauth/mcp/authorize", "/login"} {
		req := httptest.NewRequest("GET", "/internal/frontend/check", nil)
		req.Header.Set("X-Frontend-Path", path+"?redirect_uri=http%3A%2F%2F127.0.0.1%3A51123%2Fcallback")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, 204, w.Code)
		policy := w.Header().Get("Content-Security-Policy")
		if path == "/oauth/mcp/authorize" {
			require.Contains(t, policy, "http://127.0.0.1:51123")
		} else {
			require.NotContains(t, policy, "http://")
		}
	}
}

func (s frontendTestSettings) GetPublicTransitRuntime(context.Context) service.PublicTransitRuntime {
	return service.PublicTransitRuntime{PageEnabled: s.enabled}
}
func TestFrontendPageGate(t *testing.T) {
	for _, tc := range []struct {
		path    string
		enabled bool
		status  int
	}{
		{"/", false, 204}, {"/admin/users", false, 204},
		{"/public/transit", false, 403}, {"/public/transit/?x=1", false, 403},
		{"/public/transit", true, 204}, {"/public%2ftransit", false, 403}, {"", false, 403},
	} {
		r := gin.New()
		RegisterFrontendRoutes(r, frontendTestSettings{tc.enabled})
		req := httptest.NewRequest("GET", "/internal/frontend/check", nil)
		req.Header.Set("X-Frontend-Path", tc.path)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Errorf("path %q enabled %v: got %d want %d", tc.path, tc.enabled, w.Code, tc.status)
		}
	}
}
