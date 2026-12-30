package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/gatewaytrial"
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
	var traffic gatewaytrial.Traffic
	require.True(t, traffic.Begin("POST", "/v1/responses"))
	registerGatewayTrial(group, r, func(c *gin.Context) {
		if c.GetHeader("grant") != "ok" {
			c.AbortWithStatus(http.StatusForbidden)
		}
	}, &traffic, gatewaytrial.Build{Version: "v2", Commit: "abc123"})
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest("GET", "/admin/gateway-trial", nil))
	require.Contains(t, w.Body.String(), `"builtin":{"active":1,"total":1,"last_minute":1}`)
	require.Contains(t, w.Body.String(), `"builtin_build":{"version":"v2","commit":"abc123"}`)
	require.NotContains(t, w.Body.String(), "standalone_build")
	traffic.Finish()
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
	require.Equal(t, 403, do("PUT", `{"mode":"wave"}`, ""))
	require.Equal(t, 400, do("PUT", `{"mode":"wave","percent":95}`, "ok"))
	require.Equal(t, 400, do("PUT", `{"mode":"wave","users":[2]}`, "ok"))
	require.NoError(t, m.Set("{gateway-trial}:ready:v1", `{"Epoch":"one","SupportsWave":true}`))
	require.Equal(t, 200, do("PUT", `{"mode":"wave","started_at":1}`, "ok"))
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest("GET", "/admin/gateway-trial", nil))
	require.Contains(t, w.Body.String(), `"percent":5`)
	require.Contains(t, w.Body.String(), `"next_at":`)
	require.Equal(t, 200, do("PUT", `{"mode":"builtin"}`, "ok"))
}

func TestGatewayTrialLocalDecision(t *testing.T) {
	m := miniredis.RunT(t)
	cache := redis.NewClient(&redis.Options{Addr: m.Addr()})
	defer cache.Close()
	engine := gin.New()
	RegisterGatewayDecision(engine, cache, nil)
	req := httptest.NewRequest("GET", "/_gateway_decide", nil)
	req.Header.Set("X-Trial-Path", "/v1/models")
	req.Header.Set("X-Trial-Method", "GET")
	do := func(status int, target string) {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		require.Equal(t, status, w.Code)
		require.Equal(t, target, w.Header().Get("X-Trial-Decision"))
	}
	do(404, "")
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("X-Forwarded-For", "192.0.2.1")
	do(404, "")
	req.Header.Del("X-Forwarded-For")
	do(204, "builtin")
	require.NoError(t, m.Set("{gateway-trial}:policy:v1", `{"mode":"standalone","epoch":"old"}`))
	do(204, "standalone")
	require.NoError(t, gatewaytrial.Switch(t.Context(), cache, gatewaytrial.Policy{Mode: gatewaytrial.Builtin}))
	do(204, "builtin")
}
