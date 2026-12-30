package middleware

import (
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func IsDeveloper(c *gin.Context) bool {
	role, _ := GetUserRoleFromContext(c)
	return role == service.RoleDeveloper
}

// 只检查 Gin 匹配的路由模板，避免把用户端的兑换、购买和订单查询一起禁用。
func developerRouteAllowed(method, path string) bool {
	_, route, admin := strings.Cut(path, "/admin/")
	if !admin {
		return true
	}
	section, sub, _ := strings.Cut(route, "/")
	switch section {
	case "accounts", "openai", "gemini", "antigravity", "grok", "cn-providers", "scheduled-test-plans",
		"channels", "channel-monitors", "channel-monitor-templates", "payment", "orders", "promo-codes", "redeem-codes":
		return false
	case "channel-monitor-v2":
		return sub != "config"
	case "settings":
		return !strings.HasPrefix(sub, "openai-oauth-ipv6-pool") && !strings.HasPrefix(sub, "admin-api-key")
	case "backups", "data-management":
		// 完整数据库备份包含账号凭证、管理密钥和成本。
		return strings.HasPrefix(sub, "image-storage")
	case "api-keys", "qqbot":
		return false
	case "users":
		switch sub {
		case ":id":
			return method == http.MethodPut || method == http.MethodGet
		case ":id/auth-identities", ":id/chat-group/binding", ":id/balance", ":id/balance-history",
			":id/api-keys", ":id/replace-group", ":id/platform-quotas", ":id/platform-quotas/reset":
			return false
		}
	case "proxies":
		return !strings.HasSuffix(sub, "/accounts")
	}
	return true
}
