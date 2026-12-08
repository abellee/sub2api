package handler

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestMediaUpstreamLinksAdminProxy(t *testing.T) {
	var gotPath, gotQuery, gotMethod string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer management-secret", r.Header.Get("Authorization"))
		gotPath, gotQuery, gotMethod = r.URL.Path, r.URL.RawQuery, r.Method
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"domains":[],"links":[],"total":0,"page":2}`))
	}))
	defer upstream.Close()
	root := t.TempDir()
	cfg := DefaultMediaHubSettings()
	cfg.MediadBaseURL, cfg.ManagementToken, cfg.StorePath = upstream.URL, "management-secret", filepath.Join(root, "bindings.json")
	h, err := NewMediaHubController(filepath.Join(root, "settings.json"), cfg, nil)
	require.NoError(t, err)
	router := gin.New()
	h.RegisterAdmin(router.Group("/admin", func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer admin" {
			c.AbortWithStatus(401)
		}
	}))
	call := func(method, path, body, auth string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/admin/media-service/agent"+path, strings.NewReader(body))
		r.Header.Set("Authorization", auth)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	require.Equal(t, 401, call("GET", "/upstream-links", "", "").Code)
	require.Equal(t, 200, call("GET", "/upstream-links?domain=cdn.example.com&page=2&page_size=20&unexpected=ignored", "", "Bearer admin").Code)
	require.Equal(t, "/management/upstream-links", gotPath)
	require.Equal(t, "domain=cdn.example.com&page=2&page_size=20", gotQuery)
	require.Equal(t, 200, call("PUT", "/upstream-links/whitelist", `{"domain":"cdn.example.com","allowed":true}`, "Bearer admin").Code)
	require.Equal(t, "/management/upstream-links/whitelist", gotPath)
	require.Equal(t, "PUT", gotMethod)
	require.Equal(t, 404, call("DELETE", "/upstream-links/whitelist", "", "Bearer admin").Code)
}
