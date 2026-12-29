package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestOAuthIPv6PoolSettings(t *testing.T) {
	h := &SettingHandler{settingService: service.NewSettingService(newTestSettingRepo(), &config.Config{})}
	r := gin.New()
	r.GET("/", h.GetOAuthIPv6PoolSettings)
	r.PUT("/", h.UpdateOAuthIPv6PoolSettings)
	call := func(method, body string, status int) string {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		var resp struct {
			Data json.RawMessage `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		return string(resp.Data)
	}
	require.JSONEq(t, `{"scope":"oauth","model_brands":[],"cidr":"","interface":"","interval_minutes":60,"initial_size":100,"min_free":20,"grow_by":100,"idle_minutes":60,"max_size":5000}`, call(http.MethodGet, "", 200))
	valid := `{"scope":"all","model_brands":["openai","gemini"],"cidr":"2001:db8::/64","interface":"eth0","interval_minutes":15,"initial_size":20,"min_free":10,"grow_by":30,"idle_minutes":120,"max_size":300}`
	require.JSONEq(t, valid, call(http.MethodPut, strings.Replace(valid, "2001:db8::/64", "2001:db8::2/64", 1), 200))
	for _, invalid := range []string{
		strings.Replace(valid, "all", "invalid", 1),
		strings.Replace(valid, "gemini", "unknown", 1),
		strings.Replace(valid, "eth0", "lo", 1),
		strings.Replace(valid, "2001:db8::/64", "", 1),
		strings.Replace(valid, "2001:db8::/64", "fd00::/64", 1),
		strings.Replace(valid, "15,", "0,", 1),
	} {
		call(http.MethodPut, invalid, 400)
	}
	for _, bad := range []string{"{}", strings.Replace(valid, "20,", "0,", 1), strings.Replace(valid, "10,", "21,", 1), strings.Replace(valid, "30,", "0,", 1), strings.Replace(valid, "120,", "0,", 1), strings.Replace(valid, "300}", "12}", 1)} {
		call(http.MethodPut, bad, 400)
	}
	require.JSONEq(t, valid, call(http.MethodGet, "", 200))
	all := strings.Replace(valid, `["openai","gemini"]`, `[]`, 1)
	require.JSONEq(t, all, call(http.MethodPut, all, 200))
	require.JSONEq(t, all, call(http.MethodGet, "", 200))
}
