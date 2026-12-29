package admin

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestOAuthRequestLatencyHandler(t *testing.T) {
	h := NewOpsHandler(&service.OpsService{})
	for _, tc := range []struct {
		role, id string
		status   int
	}{
		{service.RoleDeveloper, "2", 403},
		{service.RoleAdmin, "-1", 400},
		{service.RoleAdmin, "", 400},
		{service.RoleAdmin, "2", 200},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set(string(middleware.ContextKeyUserRole), tc.role)
		c.Request = httptest.NewRequest(http.MethodGet, "/ops/oauth-requests?account_id="+tc.id, nil)
		h.GetOAuthRequests(c)
		require.Equal(t, tc.status, w.Code)
		if tc.status == 200 {
			require.Contains(t, w.Body.String(), `"requests":[]`)
			require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		}
	}
}
