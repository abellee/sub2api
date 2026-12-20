package admin

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPaymentServiceConfig(t *testing.T) {
	token := strings.Repeat("t", 32)
	path := filepath.Join(t.TempDir(), "token")
	require.NoError(t, os.WriteFile(path, []byte(token), 0600))
	t.Setenv("PAYD_ADMIN_TOKEN_FILE", path)
	t.Setenv("PAYD_INTERNAL_URL", "")
	call := func(method string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(method, "/api/v1/admin/payment/service?timezone=UTC", strings.NewReader(`{"secrets":{"key":"test-value"}}`))
		c.Request.Header.Set("Authorization", "Bearer user-token")
		(&PaymentHandler{}).PaymentServiceConfig(c)
		return w
	}
	require.Equal(t, 503, call("GET").Code)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/internal/config" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("unexpected request")
		}
		if r.Method == "PUT" {
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), "test-value") {
				t.Error("missing settings")
			}
			w.WriteHeader(409)
			io.WriteString(w, `{"msg":"pending"}`)
			return
		}
		io.WriteString(w, `{"ready":true,"config":{"pid":"1001"},"configured":{"key":true},"secrets":{"key":"test-value"}}`)
	}))
	defer server.Close()
	t.Setenv("PAYD_INTERNAL_URL", server.URL)
	w := call("GET")
	require.Equal(t, 200, w.Code)
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	require.Contains(t, w.Body.String(), "1001")
	require.NotContains(t, w.Body.String(), "test-value")
	require.NotContains(t, w.Body.String(), token)
	w = call("PUT")
	require.Equal(t, 409, w.Code)
	require.Contains(t, w.Body.String(), "pending")
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, server.URL+"/internal/config", 307) }))
	defer redirect.Close()
	t.Setenv("PAYD_INTERNAL_URL", redirect.URL)
	require.Equal(t, 502, call("PUT").Code)
}
