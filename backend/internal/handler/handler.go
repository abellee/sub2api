package handler

import (
	"database/sql"
	"github.com/Wei-Shaw/sub2api/internal/gatewaytrial"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/securityaudit"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// AdminHandlers contains all admin-related HTTP handlers
type AdminHandlers struct {
	R2Buckets                *admin.R2BucketHandler
	ThreeNetworkOptimization *admin.ThreeNetworkOptimizationHandler

	Dashboard              *admin.DashboardHandler
	User                   *admin.UserHandler
	Group                  *admin.GroupHandler
	Account                *admin.AccountHandler
	Announcement           *admin.AnnouncementHandler
	DataManagement         *admin.DataManagementHandler
	Backup                 *admin.BackupHandler
	OAuth                  *admin.OAuthHandler
	OpenAIOAuth            *admin.OpenAIOAuthHandler
	GeminiOAuth            *admin.GeminiOAuthHandler
	AntigravityOAuth       *admin.AntigravityOAuthHandler
	GrokOAuth              *admin.GrokOAuthHandler
	CNProvider             *admin.CNProviderHandler
	Proxy                  *admin.ProxyHandler
	Redeem                 *admin.RedeemHandler
	Promo                  *admin.PromoHandler
	Setting                *admin.SettingHandler
	Ops                    *admin.OpsHandler
	System                 *admin.SystemHandler
	Subscription           *admin.SubscriptionHandler
	Usage                  *admin.UsageHandler
	UserAttribute          *admin.UserAttributeHandler
	ErrorPassthrough       *admin.ErrorPassthroughHandler
	TLSFingerprintProfile  *admin.TLSFingerprintProfileHandler
	Plugin                 *admin.PluginHandler
	APIKey                 *admin.AdminAPIKeyHandler
	ScheduledTest          *admin.ScheduledTestHandler
	Channel                *admin.ChannelHandler
	ChannelMonitor         *admin.ChannelMonitorHandler
	ChannelMonitorTemplate *admin.ChannelMonitorRequestTemplateHandler
	ContentModeration      *admin.ContentModerationHandler
	PromptAudit            *securityaudit.PromptAdminHandler
	Payment                *admin.PaymentHandler
	Affiliate              *admin.AffiliateHandler
	Compliance             *admin.ComplianceHandler
	AuditLog               *admin.AuditLogHandler
	WechatGroupQR          *admin.WechatGroupQRHandler
	AppCatalog             *admin.AppCatalogHandler
	IQDetect               *admin.IQDetectHandler
}

// Handlers contains all HTTP handlers
type Handlers struct {
	GatewayBuild     gatewaytrial.Build
	Domains          *DomainHandler
	Trial            *gatewaytrial.Runtime
	BuiltinTraffic   gatewaytrial.Traffic
	Quality          *QualityHandler
	InflationMonitor *InflationMonitorHandler
	MediaHub         *MediaHubController
	MediaLinks       *mediahub.ResultLinkStore
	MediaCallbacks   *service.MediaCallbacks
	CreativeDB       *sql.DB
	Auth             *AuthHandler
	User             *UserHandler
	MCPOAuth         *MCPOAuthHandler
	APIKey           *APIKeyHandler
	Usage            *UsageHandler
	Redeem           *RedeemHandler
	Subscription     *SubscriptionHandler
	Announcement     *AnnouncementHandler
	ChannelMonitor   *ChannelMonitorUserHandler
	IQDetectPublic   *IQDetectPublicHandler
	ChannelMonitorV2 *ChannelMonitorV2Handler
	Admin            *AdminHandlers
	Gateway          *GatewayHandler
	OpenAIGateway    *OpenAIGatewayHandler
	Setting          *SettingHandler
	Totp             *TotpHandler
	Passkey          *PasskeyHandler
	Payment          *PaymentHandler
	PaymentWebhook   *PaymentWebhookHandler
	AvailableChannel *AvailableChannelHandler
	ModelPlaza       *ModelPlazaHandler
	AsyncImage       *AsyncImageHandler
	BatchImage       *BatchImageHandler
	PublicTransit    *PublicTransitHandler
}

// BuildInfo contains build-time information
type BuildInfo struct {
	Commit    string
	Version   string
	BuildType string // "source" for manual builds, "release" for CI builds
}

func (b BuildInfo) GatewayBuild() gatewaytrial.Build {
	return gatewaytrial.Build{Version: b.Version, Commit: b.Commit}
}
