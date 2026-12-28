package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestLocalBalanceClassification(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	require.Equal(t, service.OpsUserBalanceErrorType, opsBalanceErrorType(c, "billing_error", "INSUFFICIENT_BALANCE", ""))
	service.SetOpsUpstreamError(c, 403, "insufficient balance", "")
	require.Empty(t, opsBalanceErrorType(c, "insufficient_balance", "INSUFFICIENT_BALANCE", "insufficient balance"))
	require.Empty(t, c.Writer.Header().Get("X-Sub2api-Error-Handled"))
	markOpsUserBalanceError(c, service.ErrInsufficientBalance)
	require.Equal(t, "1", c.Writer.Header().Get("X-Sub2api-Error-Handled"))
	require.Equal(t, service.OpsUserBalanceErrorType, opsBalanceErrorType(c, costGuardErrorType, "503", "custom message"))
	markOpsUserBalanceError(c, &service.CostGuardRejectedError{Unpriced: true})
	require.Empty(t, opsBalanceErrorType(c, costGuardErrorType, "403", "insufficient balance"))
	require.True(t, service.IsUserBalanceError(service.ErrInsufficientBalance))
	require.True(t, service.IsUserBalanceError(&service.CostGuardRejectedError{Message: "custom"}))
	require.False(t, service.IsUserBalanceError(&service.CostGuardRejectedError{Message: "custom", Unpriced: true}))
	require.False(t, service.IsUserBalanceError(errors.New("insufficient balance")))
}

func TestGatewayTrialBalanceRejection(t *testing.T) {
	for _, tc := range []struct {
		name     string
		err      error
		excluded bool
	}{
		{"balance", &service.CostGuardRejectedError{StatusCode: 503, Message: "custom"}, true},
		{"billing unavailable", service.ErrBillingServiceUnavailable, false},
		{"unpriced", &service.CostGuardRejectedError{StatusCode: 503, Unpriced: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			markOpsUserBalanceError(c, tc.err)
			require.Equal(t, tc.excluded, c.Writer.Header().Get("X-Sub2api-Error-Handled") == "1")
			status, _, _, _ := billingErrorDetails(tc.err)
			require.Equal(t, http.StatusServiceUnavailable, status)
			require.Equal(t, tc.excluded, excludeFromGatewayTrialFailures(c))
		})
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	service.SetOpsUpstreamError(c, http.StatusServiceUnavailable, "upstream unavailable", "")
	require.True(t, excludeFromGatewayTrialFailures(c))
}

func TestWebSocketBalanceRejectionHasExplicitLocalRecord(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Writer.WriteHeader(101)
	markOpsUserBalanceError(c, service.ErrInsufficientBalance)
	stream, ok := service.GetOpsStreamError(c)
	require.True(t, ok)
	require.True(t, stream.RequestScoped)
	require.Equal(t, 403, stream.IntendedStatus)
	require.Equal(t, service.OpsUserBalanceErrorType, opsBalanceErrorType(c, stream.ErrType, stream.Code, stream.Message))
}

func TestOpsInflightBalanceBusy(t *testing.T) {
	for _, protocol := range []string{"http", "mcp", "google", "responses-sse", "chat-sse", "websocket", "upstream"} {
		t.Run(protocol, func(t *testing.T) {
			ops, next := creativeOpsTest(t)
			router := gin.New()
			router.Use(OpsErrorLoggerMiddleware(ops))
			path := "/v1/chat/completions"
			if protocol == "responses-sse" {
				path = "/v1/responses"
			}
			status, code, message, _ := billingErrorDetails(service.ErrInflightBalanceBusy)
			require.Equal(t, http.StatusTooManyRequests, status)
			require.Equal(t, "rate_limit_exceeded", code)
			router.POST(path, func(c *gin.Context) {
				if protocol == "upstream" {
					// 同样的文案和状态码，只有本地预留冲突才排除。
					service.SetOpsUpstreamError(c, status, message, "")
				} else {
					markOpsUserBalanceError(c, service.ErrInflightBalanceBusy)
				}
				switch protocol {
				case "websocket":
					c.Status(http.StatusSwitchingProtocols)
					service.MarkOpsStreamErrorValue(c, service.OpsStreamError{ErrType: code, Code: "429", Message: message, IntendedStatus: status, RequestScoped: true})
				case "google":
					googleErrorWithType(c, status, code, "", message)
				case "responses-sse", "chat-sse":
					c.Writer.WriteHeaderNow()
					(&OpenAIGatewayHandler{}).handleStreamingAwareError(c, status, code, message, true)
				default:
					(&OpenAIGatewayHandler{}).handleStreamingAwareError(c, status, code, message, false)
				}
			})
			for range 2 {
				req := httptest.NewRequest(http.MethodPost, path, nil)
				if protocol == "mcp" {
					req = req.WithContext(context.WithValue(req.Context(), creativeTraceKey{}, &creativeTrace{userID: 2}))
				}
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				entry := next()
				require.Equal(t, status, entry.StatusCode)
				require.Equal(t, message, entry.ErrorMessage)
				if protocol == "upstream" {
					require.Equal(t, "provider", entry.ErrorOwner)
					require.False(t, entry.IsBusinessLimited)
					continue
				}
				if protocol == "http" {
					require.Equal(t, status, rec.Code)
					require.Contains(t, rec.Body.String(), code)
				}
				if protocol == "mcp" {
					require.Equal(t, "mcp", entry.ErrorSource)
				}
				require.Equal(t, "billing_error", entry.ErrorType)
				require.True(t, entry.IsBusinessLimited)
				require.Equal(t, "request", entry.ErrorPhase)
				require.Equal(t, "client", entry.ErrorOwner)
				require.Equal(t, "P3", entry.Severity)
				require.Nil(t, entry.UpstreamStatusCode)
			}
		})
	}
}
