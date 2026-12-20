package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestGatewayTrialAdmin(t *testing.T) {
	m := miniredis.RunT(t)
	r := redis.NewClient(&redis.Options{Addr: m.Addr()})
	defer r.Close()
	engine := gin.New()
	group := engine.Group("/admin")
	registerGatewayTrial(group, r, func(c *gin.Context) {
		if c.GetHeader("grant") != "ok" {
			c.AbortWithStatus(http.StatusForbidden)
		}
	})
	do := func(method, body, grant string) int {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/admin/gateway-trial", strings.NewReader(body))
		req.Header.Set("grant", grant)
		engine.ServeHTTP(w, req)
		return w.Code
	}
	require.Equal(t, 200, do("GET", "", ""))
	require.Equal(t, 403, do("PUT", `{"mode":"builtin"}`, ""))
	require.Equal(t, 400, do("PUT", `{"mode":"users"}`, "ok"))
	require.Equal(t, 409, do("PUT", `{"mode":"standalone"}`, "ok"))
	require.Equal(t, 200, do("PUT", `{"mode":"builtin"}`, "ok"))
}
