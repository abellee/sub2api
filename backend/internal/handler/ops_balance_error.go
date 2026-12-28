package handler

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const opsUserBalanceErrorKey = "ops_local_user_balance_error"

// Only locally rejected requests belong to the user's balance history. An
// upstream account can return the same words/code and must still fail over.
func opsBalanceErrorType(c *gin.Context, errType, code, message string) string {
	if value, ok := c.Get(opsUserBalanceErrorKey); ok {
		marked, _ := value.(string)
		return marked
	}
	if hasOpsUpstreamErrorContext(c) {
		return ""
	}
	if errType == service.OpsUserBalanceErrorType || strings.EqualFold(code, opsCodeInsufficientBalance) {
		return service.OpsUserBalanceErrorType
	}
	msg := strings.ToLower(message)
	if strings.Contains(msg, opsErrInsufficientBalance) ||
		strings.Contains(msg, opsErrInsufficientAccountBalance) ||
		strings.Contains(msg, "用户余额不足") {
		return service.OpsUserBalanceErrorType
	}
	return ""
}

// WebSocket checks occur after upgrade, so a close frame alone cannot record
// the first local rejection. Mark it explicitly without changing the wire reply.
func markOpsUserBalanceError(c *gin.Context, err error) {
	var kind string
	switch {
	case errors.Is(err, service.ErrInflightBalanceBusy):
		// 预留冲突每次都要记录，不能触发余额不足的按充值周期去重。
		kind = "billing_error"
	case errors.Is(err, service.ErrBillingServiceUnavailable):
		middleware.RecordGatewayTrialCause(c, err)
	case service.IsUserBalanceError(err):
		kind = service.OpsUserBalanceErrorType
		// 保留本站的余额提示，避免入口代理将其替换为通用上游错误。
		service.MarkUpstreamClientErrorHandled(c)
	}
	c.Set(opsUserBalanceErrorKey, kind)
	if kind == service.OpsUserBalanceErrorType && c.Writer.Status() == http.StatusSwitchingProtocols {
		status, code, message, _ := billingErrorDetails(err)
		service.MarkOpsStreamErrorValue(c, service.OpsStreamError{
			ErrType: code, Message: message, IntendedStatus: status, RequestScoped: true,
		})
	}
}
