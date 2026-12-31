package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	ratelimit "github.com/Wei-Shaw/sub2api/internal/middleware"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"time"
)

func RegisterDesktopSetupRoutes(v1 *gin.RouterGroup, h *handler.Handlers, jwt middleware.JWTAuthMiddleware, audit middleware.AuditLogMiddleware, settings *service.SettingService, limiter *middleware.PanelRateLimiter, store *redis.Client) {
	if store == nil || h.User == nil || h.APIKey == nil {
		return
	}
	setup := handler.NewDesktopSetup(h, store)
	router := v1.Group("", func(c *gin.Context) { c.Header("Cache-Control", "no-store"); c.Next() })
	guard := middleware.BackendModeUserGuard(settings)
	router.POST("/user/desktop/setup/authorize", gin.HandlerFunc(jwt), guard, limiter.Global(), gin.HandlerFunc(audit), setup.Consent)
	api := router.Group("/desktop/setup")
	limit := ratelimit.NewRateLimiter(store)
	opts := ratelimit.RateLimitOptions{FailureMode: ratelimit.RateLimitFailClose, IPv6PrefixBits: 64}
	api.POST("/oauth/start", limit.LimitWithOptions("desktop-setup-start", 15, time.Minute, opts), setup.Start)
	api.POST("/oauth/token", limit.LimitWithOptions("desktop-setup-token", 30, time.Minute, opts), setup.Token)
	api.Use(limit.LimitWithOptions("desktop-setup-api", 300, time.Minute, opts), setup.Authenticate)
	api.POST("/oauth/revoke", setup.Revoke)
	api.Use(guard, limiter.Global(), gin.HandlerFunc(audit))
	api.GET("/groups", setup.Groups)
	api.GET("/keys/:id/status", setup.KeyStatus)
	api.POST("/keys", setup.CreateKey)
}
