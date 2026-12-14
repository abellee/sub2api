package routes

import (
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/mailcaptcha"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestMailCaptchaRequiredBeforeSend(t *testing.T) {
	db := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: db.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	router := newAuthRoutesTestRouter(client)
	RegisterUserRoutes(router.Group("/api/v1"), mcpRouteHandlers(), middleware.JWTAuthMiddleware(mcpRouteNext), middleware.AuditLogMiddleware(mcpRouteNext), nil, nil, client)
	for _, path := range []string{
		"/auth/send-verify-code", "/auth/forgot-password", "/auth/oauth/pending/send-verify-code",
		"/user/account-bindings/email/send-code", "/user/notify-email/send-code", "/user/totp/send-code",
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1"+path, strings.NewReader(`{}`)))
		require.Equal(t, http.StatusBadRequest, rec.Code, path)
		require.Contains(t, rec.Body.String(), "IMAGE_CAPTCHA_INVALID", path)
	}
}

func TestMailCaptchaSingleUse(t *testing.T) {
	db := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: db.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	router := newAuthRoutesTestRouter(client)
	var sends atomic.Int32
	router.POST("/send", mailcaptcha.New(client).Require, func(c *gin.Context) { sends.Add(1); c.Status(http.StatusNoContent) })
	issue := func() (string, string) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/image-captcha", nil))
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
		var result struct{ Data map[string]string }
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
		require.Len(t, result.Data, 2)
		encoded, ok := strings.CutPrefix(result.Data["image"], "data:image/png;base64,")
		require.True(t, ok)
		_, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded)))
		require.NoError(t, err)
		id := result.Data["id"]
		answer, err := db.Get("auth:mail-captcha:" + id)
		require.NoError(t, err)
		return id + ".", strings.ToLower(answer)
	}
	send := func(proof string) int {
		req := httptest.NewRequest(http.MethodPost, "/send", nil)
		req.Header.Set("X-Image-Captcha", proof)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec.Code
	}
	id, code := issue()
	require.Equal(t, 400, send(id+"00000"))
	require.Equal(t, 400, send(id+code))
	id, code = issue()
	db.FastForward(5 * time.Minute)
	require.Equal(t, 400, send(id+code))
	require.Zero(t, sends.Load())
	id, code = issue()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { send(id + code) })
	}
	wg.Wait()
	require.EqualValues(t, 1, sends.Load())
	require.Equal(t, 400, send(id+code))
	db.SetError("unavailable")
	require.Equal(t, 503, send(id+code))
	require.EqualValues(t, 1, sends.Load())
}
