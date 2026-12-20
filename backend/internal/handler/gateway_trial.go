package handler

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/gatewaytrial"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// excludeFromGatewayTrialFailures 排除上游错误和用户余额不足。预检拒绝码可自定义为 5xx。
func excludeFromGatewayTrialFailures(c *gin.Context) bool {
	return c.GetString(opsUserBalanceErrorKey) == service.OpsUserBalanceErrorType ||
		hasOpsUpstreamErrorContext(c) || c.GetString(service.OpsUpstreamErrorMessageKey) != ""
}

// JSON credential fields are handled by the same sanitizer as Ops. Mask tokens
// also embedded in plain messages, including exceptions without a JSON body.
var trialSecret = regexp.MustCompile(`(?i)\b(bearer\s+|basic\s+|sk-|(?:authorization|x-api-key|api[_-]?key|password|token|secret|cookie)["']?\s*[:=]\s*["']?(?:bearer\s+|basic\s+)?)[^\s"',}&]+`)

func maskTrialSecrets(s string) string {
	return trialSecret.ReplaceAllString(service.SanitizeUpstreamErrorMessage(s), "$1[REDACTED]")
}

func NewGatewayFailure(requestID, code, raw string) gatewaytrial.Failure {
	text, truncated := service.SanitizeOpsErrorBodyForQueue(raw)
	return gatewaytrial.Failure{RequestID: maskTrialSecrets(requestID), Code: maskTrialSecrets(code), Raw: maskTrialSecrets(text), Truncated: truncated, At: time.Now().UnixMilli()}
}

func observeGatewayTrial(c *gin.Context, w *opsCaptureWriter, trial *gatewaytrial.Runtime) {
	panicValue := recover()
	status := c.Writer.Status()
	if panicValue == nil {
		if !c.Writer.Written() && status == http.StatusOK {
			return
		}
		if status < 500 || excludeFromGatewayTrialFailures(c) {
			trial.Observe(nil)
			return
		}
	}
	id, _ := c.Request.Context().Value(ctxkey.RequestID).(string)
	if id == "" {
		id = c.Writer.Header().Get("X-Request-ID")
	}
	var failure gatewaytrial.Failure
	if panicValue != nil {
		status = http.StatusInternalServerError
		failure = NewGatewayFailure(id, "panic", fmt.Sprint(panicValue))
	} else {
		body := w.capturedBytes()
		parsed := parseOpsErrorResponse(body)
		code := parsed.Code
		if code == "" {
			code = parsed.ErrorType
		}
		cause, _ := c.Get(middleware.GatewayTrialCause)
		if cause == nil && c.Errors.Last() != nil {
			cause = c.Errors.Last().Err
		}
		if err, ok := cause.(error); ok {
			failure = NewGatewayFailure(id, code, err.Error())
			response, truncated := service.SanitizeOpsErrorBodyForQueue(string(body))
			failure.Response = maskTrialSecrets(response)
			failure.Truncated = failure.Truncated || truncated
		} else {
			failure = NewGatewayFailure(id, code, string(body))
		}
		failure.Truncated = failure.Truncated || len(body) == opsCaptureWriterLimit
	}
	failure.ClientRequestID, _ = c.Request.Context().Value(ctxkey.ClientRequestID).(string)
	if credential := middleware.GatewayCredential(c.Request.Header); credential != "" {
		for _, field := range []*string{&failure.RequestID, &failure.ClientRequestID, &failure.Code, &failure.Raw, &failure.Response} {
			*field = strings.ReplaceAll(*field, credential, "[REDACTED]")
		}
	}
	failure.Status = status
	trial.Observe(&failure)
	if panicValue != nil {
		panic(panicValue)
	}
}
