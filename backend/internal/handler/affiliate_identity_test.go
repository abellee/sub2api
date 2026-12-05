package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAffiliateIdentityCookieAndOAuthRedirect(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{}
	cfg.JWT.Secret = "test-affiliate-secret"
	handler := &AuthHandler{cfg: cfg}
	router := gin.New()
	var captured *service.AffiliateIdentity
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(service.WithSessionBinding(c.Request.Context(), &service.SessionBinding{IP: "203.0.113.1"}))
	})
	router.Use(handler.AffiliateIdentityContext())
	router.GET("/", func(c *gin.Context) {
		captured = service.AffiliateIdentityFromContext(c.Request.Context())
		c.Status(http.StatusOK)
	})
	fingerprint := strings.Repeat("a", 64)
	first := httptest.NewRequest(http.MethodGet, "/", nil)
	first.Header.Set("Origin", "https://example.com")
	first.Header.Set("X-Affiliate-Fingerprint", fingerprint)
	firstRecorder := httptest.NewRecorder()
	router.ServeHTTP(firstRecorder, first)
	require.NotNil(t, captured)
	saved := *captured
	require.NotEmpty(t, saved.DeviceHash)
	require.NotEmpty(t, saved.FingerprintHash)
	require.NotEqual(t, fingerprint, saved.FingerprintHash)
	cookies := firstRecorder.Result().Cookies()
	require.Len(t, cookies, 2)
	redirect := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, cookie := range cookies {
		require.True(t, cookie.HttpOnly)
		require.True(t, cookie.Secure)
		require.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
		redirect.AddCookie(cookie)
	}
	router.ServeHTTP(httptest.NewRecorder(), redirect)
	require.Equal(t, saved, *captured, "OAuth callback preserves the device and browser evidence")

	forged := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, cookie := range cookies {
		copy := *cookie
		copy.Value += "tampered"
		forged.AddCookie(&copy)
	}
	router.ServeHTTP(httptest.NewRecorder(), forged)
	require.NotEqual(t, saved.DeviceHash, captured.DeviceHash)
	require.Empty(t, captured.FingerprintHash)
	require.Equal(t, saved.IPHash, captured.IPHash)
}

func TestAffiliateIdentityHashSeparatesSignals(t *testing.T) {
	require.Empty(t, affiliateIdentityHash("key", "ip", ""))
	require.NotEqual(t, affiliateIdentityHash("key", "ip", "same"), affiliateIdentityHash("key", "device", "same"))
	require.False(t, validAffiliateDevice("key", strings.Repeat("a", 64)+".forged"))
}
