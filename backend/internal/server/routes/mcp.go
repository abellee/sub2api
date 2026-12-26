package routes

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/managementmcp"
	ratelimit "github.com/Wei-Shaw/sub2api/internal/middleware"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

// MCP limits fail closed and count an IPv6 /64 as one client, so rotating
// addresses within one allocation does not multiply the budget.
var mcpRateLimitOptions = ratelimit.RateLimitOptions{FailureMode: ratelimit.RateLimitFailClose, IPv6PrefixBits: 64}

const monitorOAuthRevisionKey = "settings:monitor_oauth:revision"

type monitorOAuthRevisions struct{ client *redis.Client }

func (r monitorOAuthRevisions) Current(ctx context.Context) (string, error) {
	value, err := r.client.Get(ctx, monitorOAuthRevisionKey).Result()
	if errors.Is(err, redis.Nil) {
		return "", nil
	}
	return value, err
}

func (r monitorOAuthRevisions) Advance(ctx context.Context) error {
	return r.client.Set(ctx, monitorOAuthRevisionKey, time.Now().UnixNano(), 2*time.Minute).Err()
}

// RegisterMCPRoutes exposes MCP over HTTP and reuses the normal management
// routes in a private router, preserving ownership checks, guards and audit.
func RegisterMCPRoutes(v1 *gin.RouterGroup, h *handler.Handlers, audit middleware.AuditLogMiddleware,
	stepUp middleware.StepUpAuthMiddleware, settings *service.SettingService,
	limiter *middleware.PanelRateLimiter, allowedOrigins []string, redisClient *redis.Client,
) {
	if settings != nil && redisClient != nil {
		settings.SetMonitorOAuthRevisions(monitorOAuthRevisions{redisClient})
	}
	inner := gin.New()
	inner.Use(gin.Recovery())
	api := inner.Group("/api/v1")
	RegisterUserRoutes(api, h, middleware.JWTAuthMiddleware(managementmcp.DispatchAuth(false)), audit, settings, limiter, redisClient)
	RegisterAdminRoutes(api, h, middleware.AdminAuthMiddleware(managementmcp.DispatchAuth(true)), audit, stepUp, settings, limiter)
	transport := managementmcp.NewHandler(inner, allowedOrigins)
	var handlers []gin.HandlerFunc
	if redisClient != nil {
		// Bound token probes per network before authentication reaches the database.
		handlers = append(handlers, ratelimit.NewRateLimiter(redisClient).LimitWithOptions("mcp-transport", 600, time.Minute, mcpRateLimitOptions))
	}
	registerMonitor := func(monitor *gin.RouterGroup, resource func(context.Context) (string, error), syncConfig bool) {
		monitor.Use(managementmcp.Authenticate(h.MCPOAuth.Service(), allowedOrigins, resource),
			monitorAccess(syncConfig), limiter.Global(), gin.HandlerFunc(audit), middleware.AdminComplianceGuard(settings))
		monitor.GET("/groups/all", h.Admin.Group.MonitorGroups)
		monitor.GET("/dashboard/snapshot-v2", limiter.Heavy(), h.Admin.Dashboard.GetSnapshotV2)
		monitor.GET("/usage/stats", limiter.Heavy(), h.Admin.Usage.Stats)
		monitor.GET("/ops/dashboard/overview", limiter.Heavy(), h.Admin.Ops.GetDashboardOverview)
		monitor.GET("/ops/user-concurrency", limiter.Heavy(), h.Admin.Ops.MonitorUserConcurrency)
		if syncConfig {
			monitor.GET("/config/:kind", h.MCPOAuth.MonitorConfig)
			monitor.PUT("/config/:kind", h.MCPOAuth.MonitorConfig)
		}
	}
	registerMonitor(v1.Group("/monitor", handlers...), h.MCPOAuth.MonitorResourceURL, false)
	registerMonitor(v1.Group("/monitor/sync", handlers...), h.MCPOAuth.MonitorSyncURL, true)
	handlers = append(handlers,
		managementmcp.Authenticate(h.MCPOAuth.Service(), allowedOrigins, h.MCPOAuth.ResourceURL),
		limiter.MCPTransport(), middleware.BackendModeUserGuard(settings))
	if x := h.MediaHub.Creative(); x != nil {
		uploads := v1.Group("/mcp")
		if redisClient != nil {
			uploads.Use(ratelimit.NewRateLimiter(redisClient).LimitWithOptions("mcp-image-upload", 60, time.Minute, mcpRateLimitOptions))
		}
		uploads.GET("/reference/client.py", x.UploadClient)
		uploads.POST("/reference/:action", x.UploadReference)
		v1.POST("/internal/creative/:tool", x.Internal, managementmcp.Authenticate(h.MCPOAuth.Service(), allowedOrigins, x.Resource), limiter.MCPTransport(), middleware.BackendModeUserGuard(settings), func(c *gin.Context) { x.Call(c, managementmcp.Principal(c.Request.Context())) })
	}
	mcp := v1.Group("/mcp", handlers...)
	for _, method := range []string{"POST", "GET", "DELETE"} {
		mcp.Handle(method, "", gin.WrapH(transport))
	}
}

// Limit the shared handlers to aggregate data, excluding user, key and account details.
func monitorAccess(syncConfig bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := managementmcp.Principal(c.Request.Context())
		if p.Scope != service.MCPScopeAdmin || p.ReadOnly == syncConfig {
			middleware.AbortWithError(c, 403, "MONITOR_FORBIDDEN", "Matching administrator grant required")
			return
		}
		middleware.SetAuditExtra(c, map[string]any{"mcp_grant_id": p.GrantID})
		q := c.Request.URL.Query()
		for key := range q {
			switch key {
			case "group_id", "start_date", "end_date", "timezone", "granularity", "start_time", "end_time", "mode", "time_range", "period", "include_site_stats":
			default:
				q.Del(key)
			}
		}
		if strings.HasSuffix(c.FullPath(), "/dashboard/snapshot-v2") {
			q.Set("include_stats", "false")
			q.Set("include_model_stats", "false")
			q.Set("include_group_stats", "true")
		}
		c.Request.URL.RawQuery = q.Encode()
		c.Next()
	}
}

// RegisterMCPOAuthRoutes exposes OAuth discovery and public-client protocol
// endpoints. Browser consent and grant management live in the JWT user router.
func RegisterMCPOAuthRoutes(r *gin.Engine, v1 *gin.RouterGroup, h *handler.Handlers, redisClient *redis.Client) {
	r.GET("/.well-known/oauth-protected-resource"+service.MonitorSyncPath, h.MCPOAuth.ResourceMetadata)
	r.GET("/.well-known/oauth-protected-resource"+service.MonitorResourcePath, h.MCPOAuth.ResourceMetadata)
	r.GET("/.well-known/oauth-protected-resource/api/v1/mcp/media", h.MCPOAuth.ResourceMetadata)
	r.GET("/.well-known/oauth-protected-resource/api/v1/mcp", h.MCPOAuth.ResourceMetadata)
	r.GET("/.well-known/oauth-protected-resource", h.MCPOAuth.ResourceMetadata)
	r.GET("/.well-known/oauth-authorization-server", h.MCPOAuth.AuthorizationMetadata)
	limit := ratelimit.NewRateLimiter(redisClient)
	oauth := v1.Group("/mcp/oauth")
	oauth.POST("/register", limit.LimitWithOptions("mcp-oauth-register", 10, time.Minute, mcpRateLimitOptions), h.MCPOAuth.Register)
	oauth.POST("/token", limit.LimitWithOptions("mcp-oauth-token", 60, time.Minute, mcpRateLimitOptions), h.MCPOAuth.Token)
	oauth.POST("/revoke", limit.LimitWithOptions("mcp-oauth-revoke", 60, time.Minute, mcpRateLimitOptions), h.MCPOAuth.RevokeToken)
}
