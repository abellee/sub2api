package handler

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strings"

	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const affiliateDeviceCookie = "sub2api_affiliate_device"

func affiliateIdentityHash(secret, kind, value string) string {
	if value == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("affiliate:" + kind + ":" + value))
	return hex.EncodeToString(mac.Sum(nil))
}

func validAffiliateDevice(secret, value string) bool {
	parts := strings.Split(value, ".")
	if len(parts) != 2 || len(parts[0]) != 64 {
		return false
	}
	if _, err := hex.DecodeString(parts[0]); err != nil {
		return false
	}
	return hmac.Equal([]byte(parts[1]), []byte(affiliateIdentityHash(secret, "cookie", parts[0])))
}

// Local services check bearer tokens without a browser cookie jar. Minting a
// random device per check creates no reusable evidence and serializes all users.
func (h *AuthHandler) CurrentUserAffiliateIdentity() gin.HandlerFunc {
	record := h.AffiliateIdentityContext()
	return func(c *gin.Context) {
		binding := service.SessionBindingFromContext(c.Request.Context())
		if binding != nil && net.ParseIP(binding.IP).IsLoopback() && net.ParseIP(c.RemoteIP()).IsLoopback() &&
			c.GetHeader("Cookie") == "" && c.GetHeader("X-Affiliate-Fingerprint") == "" &&
			c.GetHeader("Origin") == "" && c.GetHeader("Sec-Fetch-Mode") == "" {
			c.Next()
			return
		}
		record(c)
	}
}

// Runs only on panel auth/profile endpoints; API keys never create device evidence.
func (h *AuthHandler) AffiliateIdentityContext() gin.HandlerFunc {
	return func(c *gin.Context) {
		if h == nil || h.cfg == nil || h.cfg.JWT.Secret == "" {
			c.Next()
			return
		}
		c.Request = c.Request.WithContext(service.WithAffiliateIdentity(c.Request.Context(), &service.AffiliateIdentity{}))
		secret := h.cfg.JWT.Secret
		secure := c.Request.TLS != nil || strings.HasPrefix(c.GetHeader("Origin"), "https://") || c.GetHeader("X-Forwarded-Proto") == "https"
		c.SetSameSite(http.SameSiteLaxMode)
		cookie, _ := c.Cookie(affiliateDeviceCookie)
		if !validAffiliateDevice(secret, cookie) {
			var random [32]byte
			if _, err := rand.Read(random[:]); err != nil {
				c.Next()
				return
			}
			id := hex.EncodeToString(random[:])
			cookie = id + "." + affiliateIdentityHash(secret, "cookie", id)
			c.SetCookie(affiliateDeviceCookie, cookie, 180*24*60*60, "/api/v1", "", secure, true)
		}
		fingerprint := strings.ToLower(c.GetHeader("X-Affiliate-Fingerprint"))
		if decoded, err := hex.DecodeString(fingerprint); err != nil || len(decoded) != sha256.Size {
			fingerprint = ""
		}
		browserCookie, _ := c.Cookie("sub2api_affiliate_browser")
		if fingerprint != "" {
			signed := fingerprint + "." + affiliateIdentityHash(secret, "browser-cookie", fingerprint)
			if browserCookie != signed {
				c.SetCookie("sub2api_affiliate_browser", signed, 30*24*60*60, "/api/v1", "", secure, true)
			}
		} else if parts := strings.Split(browserCookie, "."); len(parts) == 2 && len(parts[0]) == 64 &&
			hmac.Equal([]byte(parts[1]), []byte(affiliateIdentityHash(secret, "browser-cookie", parts[0]))) {
			// OAuth redirects cannot send the browser header; keep the signal in a signed cookie.
			fingerprint = parts[0]
		}
		clientIP := ""
		if binding := service.SessionBindingFromContext(c.Request.Context()); binding != nil {
			clientIP = binding.IP
		}
		identity := &service.AffiliateIdentity{
			DeviceHash:      affiliateIdentityHash(secret, "device", strings.SplitN(cookie, ".", 2)[0]),
			FingerprintHash: affiliateIdentityHash(secret, "fingerprint", fingerprint),
			IPHash:          affiliateIdentityHash(secret, "ip", clientIP),
		}
		c.Request = c.Request.WithContext(service.WithAffiliateIdentity(c.Request.Context(), identity))
		if subject, ok := middleware.GetAuthSubjectFromContext(c); ok {
			h.authService.RecordAffiliateIdentity(c.Request.Context(), subject.UserID)
		}
		c.Next()
	}
}
