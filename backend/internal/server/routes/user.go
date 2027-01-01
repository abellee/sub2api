package routes

import (
	"path/filepath"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/pkg/mailcaptcha"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/setup"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

// RegisterUserRoutes 注册用户相关路由（需要认证）
func RegisterUserRoutes(
	v1 *gin.RouterGroup,
	h *handler.Handlers,
	jwtAuth middleware.JWTAuthMiddleware,
	auditLog middleware.AuditLogMiddleware,
	settingService *service.SettingService,
	panelRateLimiter *middleware.PanelRateLimiter,
	redisClient *redis.Client,
) {
	captcha := mailcaptcha.New(redisClient)
	authenticated := v1.Group("")
	authenticated.Use(gin.HandlerFunc(jwtAuth))
	authenticated.Use(middleware.BackendModeUserGuard(settingService))
	// 面板全局按用户限流：防止单个账号高频刷接口打爆数据库
	authenticated.Use(panelRateLimiter.Global())
	// 用户管理面变更类操作入审计（含 TOTP 启用/禁用、step-up 验证、密码修改等安全事件）
	authenticated.Use(gin.HandlerFunc(auditLog))
	{
		if h.Domains != nil {
			domains := authenticated.Group("/domains")
			domains.GET("/access", h.Domains.Access)
			domains.GET("/search", panelRateLimiter.Heavy(), h.Domains.Search)
			domains.POST("/check", panelRateLimiter.Heavy(), h.Domains.Check)
			domains.GET("/applications", h.Domains.Mine)
			domains.POST("/applications", panelRateLimiter.Heavy(), h.Domains.Apply)
		}
		if h.MediaHub != nil {
			h.MediaHub.RegisterUser(authenticated, panelRateLimiter.Heavy())
		}
		authenticated.GET("/documentation", handler.NewDocumentationHandler(newUIConfigStore()).ListPublished)
		authenticated.GET("/documentation/categories", handler.NewDocumentationHandler(newUIConfigStore()).Categories)
		authenticated.GET("/documentation/:id/skill", handler.NewDocumentationHandler(newUIConfigStore()).DownloadSkill)
		// 用户接口
		user := authenticated.Group("/user")
		{
			if h.Admin != nil && h.Admin.ThreeNetworkOptimization != nil {
				user.GET("/three-network-optimization", h.Admin.ThreeNetworkOptimization.UserStatus)
			}
			user.GET("/ember-pool", h.Usage.EmberPool)
			user.GET("/menu", handler.NewUserMenuHandler(newUIConfigStore()).Get)
			user.GET("/profile", h.Auth.AffiliateIdentityContext(), h.User.GetProfile)
			user.POST("/chat-group/binding-code", h.User.GetChatGroupBindingCode)
			user.POST("/chat-group/binding-code/reset", h.User.ResetChatGroupBindingCode)
			if h.MCPOAuth != nil {
				user.GET("/mcp/config", h.MCPOAuth.ConnectionConfig)
				user.GET("/mcp/grants", h.MCPOAuth.ListGrants)
				user.DELETE("/mcp/grants/:id", h.MCPOAuth.RevokeGrant)
				user.GET("/mcp/authorize", h.MCPOAuth.Preview)
				user.POST("/mcp/authorize", h.MCPOAuth.Decide)
				user.POST("/mcp/authorize/status", h.MCPOAuth.ExchangeStatus)
			}
			user.PUT("/password", h.User.ChangePassword)
			user.PUT("", h.User.UpdateProfile)
			user.GET("/aff", h.Auth.AffiliateIdentityContext(), h.User.GetAffiliate)
			user.POST("/aff/transfer", h.User.TransferAffiliateQuota)
			user.POST("/account-bindings/email/send-code", captcha.Require, h.User.SendEmailBindingCode)
			user.POST("/account-bindings/email", h.User.BindEmailIdentity)
			user.DELETE("/account-bindings/:provider", h.User.UnbindIdentity)
			user.POST("/auth-identities/bind/start", h.User.StartIdentityBinding)
			user.GET("/api-keys/:id/usage/daily", panelRateLimiter.Heavy(), h.Usage.GetMyAPIKeyDailyUsage)
			user.GET("/platform-quotas", h.User.GetMyPlatformQuotas)

			// 通知邮箱管理
			notifyEmail := user.Group("/notify-email")
			{
				notifyEmail.POST("/send-code", captcha.Require, h.User.SendNotifyEmailCode)
				notifyEmail.POST("/verify", h.User.VerifyNotifyEmail)
				notifyEmail.PUT("/toggle", h.User.ToggleNotifyEmail)
				notifyEmail.DELETE("", h.User.RemoveNotifyEmail)
			}

			// TOTP 双因素认证
			totp := user.Group("/totp")
			{
				totp.GET("/status", h.Totp.GetStatus)
				totp.GET("/verification-method", h.Totp.GetVerificationMethod)
				totp.POST("/send-code", captcha.Require, h.Totp.SendVerifyCode)
				totp.POST("/setup", h.Totp.InitiateSetup)
				totp.POST("/enable", h.Totp.Enable)
				totp.POST("/disable", h.Totp.Disable)
				// 敏感操作二次验证：授予当前会话一段时间的 step-up 权限
				totp.POST("/step-up", h.Totp.StepUp)
			}

			passkeys := user.Group("/passkeys")
			{
				passkeys.GET("", h.Passkey.List)
				passkeys.POST("/register/begin", h.Passkey.BeginRegistration)
				passkeys.POST("/register/finish", h.Passkey.FinishRegistration)
				passkeys.PATCH("/:id", h.Passkey.Rename)
				passkeys.DELETE("/:id", h.Passkey.Delete)
			}
		}

		if h.InflationMonitor != nil {
			authenticated.GET("/inflation-monitor", h.InflationMonitor.Summaries)
			authenticated.GET("/keys/:id/inflation-monitor", h.InflationMonitor.History)
		}
		// API Key管理
		keys := authenticated.Group("/keys")
		{
			keys.GET("", h.APIKey.List)
			keys.GET("/:id", h.APIKey.GetByID)
			keys.POST("", h.APIKey.Create)
			keys.POST("/aggregate", h.APIKey.Create)
			keys.PUT("/:id/aggregate", h.APIKey.Update)
			keys.PUT("/:id", h.APIKey.Update)
			keys.DELETE("/:id", h.APIKey.Delete)
		}

		// 用户可用分组（非管理员接口）
		groups := authenticated.Group("/groups")
		{
			groups.GET("/available", h.APIKey.GetAvailableGroups)
			groups.GET("/:id/models", h.APIKey.GetGroupModels)
			groups.GET("/rates", h.APIKey.GetUserGroupRates)
			groups.GET("/tier-progress", h.APIKey.GetUsageTierProgress)
			groups.GET("/recommendations", h.APIKey.GetRecommendedGroups)
			groups.GET("/categories", newGroupCategoryHandler().List)
		}

		// 用户可用渠道（非管理员接口）
		channels := authenticated.Group("/channels")
		{
			channels.GET("/available", h.AvailableChannel.List)
		}

		authenticated.GET("/usage/recap/2026", handler.AnnualRecap(filepath.Join(setup.GetDataDir(), "recap-2026")))
		authenticated.POST("/usage/recap/2026/prompt", handler.ClaimAnnualRecapPrompt(filepath.Join(setup.GetDataDir(), "recap-2026-seen")))
		authenticated.GET("/usage/recap/2026/invite", h.User.AnnualRecapInvite)
		// 使用记录（聚合统计属重查询，叠加更严格的按用户限流）
		usage := authenticated.Group("/usage")
		usage.Use(panelRateLimiter.Heavy())
		{
			usage.GET("", h.Usage.List)
			usage.GET("/errors", h.Usage.ListErrors)
			usage.GET("/errors/:id", h.Usage.GetErrorDetail)
			usage.GET("/:id", h.Usage.GetByID)
			usage.GET("/stats", h.Usage.Stats)
			// User dashboard endpoints
			usage.GET("/dashboard/stats", h.Usage.DashboardStats)
			usage.GET("/dashboard/trend", h.Usage.DashboardTrend)
			usage.GET("/dashboard/models", h.Usage.DashboardModels)
			usage.GET("/dashboard/snapshot-v2", h.Usage.DashboardSnapshotV2)
			usage.POST("/dashboard/api-keys-usage", h.Usage.DashboardAPIKeysUsage)
		}

		// 公告（用户可见）
		announcements := authenticated.Group("/announcements")
		{
			announcements.GET("", h.Announcement.List)
			announcements.GET("/:id", h.Announcement.GetByID)
			announcements.POST("/:id/read", h.Announcement.MarkRead)
			announcements.GET("/:id/reactions", h.Announcement.Reactions)
			announcements.PUT("/:id/reactions", h.Announcement.Reactions)
			announcements.DELETE("/:id/reactions", h.Announcement.Reactions)
		}

		// 卡密兑换
		redeem := authenticated.Group("/redeem")
		{
			redeem.POST("", h.Redeem.Redeem)
			redeem.GET("/history", h.Redeem.GetHistory)
		}

		// 用户订阅
		subscriptions := authenticated.Group("/subscriptions")
		{
			subscriptions.GET("", h.Subscription.List)
			subscriptions.GET("/active", h.Subscription.GetActive)
			subscriptions.GET("/progress", h.Subscription.GetProgress)
			subscriptions.GET("/summary", h.Subscription.GetSummary)
		}

		// 渠道监控（用户只读）
		monitors := authenticated.Group("/channel-monitors")
		{
			monitors.GET("", h.ChannelMonitor.List)
			monitors.GET("/:id/status", h.ChannelMonitor.GetStatus)
		}

		// V2 passive views require feature on + mode=v2 + user-side visibility.
		monitorV2 := authenticated.Group("/channel-monitor-v2")
		monitorV2.Use(panelRateLimiter.Heavy())
		monitorV2.Use(channelMonitorModeV2Guard(settingService))
		monitorV2.Use(channelMonitorUserVisibilityGuard(settingService))
		{
			monitorV2.GET("/dimensions", h.ChannelMonitorV2.Dimensions)
			monitorV2.GET("/snapshot", h.ChannelMonitorV2.Snapshot)
			monitorV2.GET("/models", h.ChannelMonitorV2.Models)
			monitorV2.GET("/matrix", h.ChannelMonitorV2.Matrix)
			monitorV2.GET("/cache-clients", h.ChannelMonitorV2.CacheClients)
			monitorV2.GET("/errors", h.ChannelMonitorV2.Errors)
			monitorV2.GET("/users", h.ChannelMonitorV2.Users)
		}
	}
}
