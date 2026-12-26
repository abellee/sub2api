package handler

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// Never persist a raw MCP envelope. Invalid arguments can contain the original
// prompt, a data URI, an upload proof or the complete signed reference URL.
var creativeTransportErrors = map[string]struct {
	status  int
	message string
}{
	"invalid_arguments": {400, "MCP 工具参数未通过校验"},
	"unknown_tool":      {400, "MCP 工具不存在"},
	"invalid_request":   {400, "MCP 请求不是有效的 JSON 对象"},
	"request_too_large": {413, "MCP 请求超过 1 MiB"},
	"connection":        {503, "MCP 连接主站时中断，请按原操作编号核实状态"},
	"invalid_response":  {502, "MCP 无法解析主站响应"},
	"host_rejected":     {502, "MCP 请求被主站拒绝"},
	"upload_client":     {503, "主站未提供可用的直传客户端"},
}

var creativeSensitive = regexp.MustCompile(`(?i)(?:https?://|data:|bearer\s+|\bsk-|(?:x-amz-signature|token|api[_-]?key|signature|password)["\x27]?\s*[:=]\s*["\x27]?)[^\s"'<>]+|[A-Za-z0-9+/=_-]{128,}`)

func creativeDiagnostic(s string) string {
	s = strings.Join(strings.Fields(strings.ReplaceAll(s, "\x00", "")), " ")
	return truncateString(creativeSensitive.ReplaceAllString(s, "[redacted]"), 2048)
}

type creativeTraceKey struct{}
type creativeTrace struct {
	userID   int64
	report   creation.ErrorReport
	recorded bool
}

// Operation IDs can be longer than the 64-byte correlation column. Keep
// the complete value in the detail and never correlate on a shared prefix.
func creativeClientID(op string) string {
	if len(op) > 64 {
		return ""
	}
	return op
}

func creativeErrorBody(r creation.ErrorReport, msg string) string {
	body, _ := json.Marshal(struct {
		creation.ErrorReport
		Message string `json:"message"`
	}{r, msg})
	return string(body)
}

func creativeOpsEntry(uid int64, r creation.ErrorReport, status int, msg string) *service.OpsInsertErrorLogInput {
	msg = creativeDiagnostic(msg)
	entry := &service.OpsInsertErrorLogInput{RequestID: "mcp_" + rand.Text(), ClientRequestID: creativeClientID(r.Operation),
		RequestPath: "/api/v1/mcp/media", InboundEndpoint: "/api/v1/mcp/media", Model: r.Model, RequestedModel: r.Model,
		ErrorMessage: msg, ErrorBody: creativeErrorBody(r, msg), ErrorSource: "mcp", ErrorOwner: "platform", ErrorPhase: "internal", ErrorType: "api_error", StatusCode: status, CreatedAt: time.Now()}
	if uid > 0 {
		entry.UserID = &uid
	}
	if r.Code == "media_failed" && r.Task != "" {
		entry.RequestID = r.Task
	}
	if status >= 400 && status < 500 {
		entry.ErrorOwner, entry.ErrorPhase, entry.ErrorType = "client", "request", "invalid_request_error"
		entry.IsBusinessLimited = status == 401 || status == 403 || status == 402 || status == 429
		switch status {
		case 401, 403:
			entry.ErrorPhase, entry.ErrorType = "auth", "authentication_error"
		case 429:
			entry.ErrorType = "rate_limit_error"
		case 402:
			entry.ErrorType = "billing_error"
		}
	}
	entry.Severity = classifyOpsSeverity(entry.ErrorType, status)
	return entry
}

func (x *Creative) receiveError(c *gin.Context, uid int64) {
	var r creation.ErrorReport
	if json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 4096)).Decode(&r) != nil {
		c.AbortWithStatus(400)
		return
	}
	spec, ok := creativeTransportErrors[r.Code]
	if !ok {
		c.AbortWithStatus(400)
		return
	}
	r = r.Safe()
	if r.Field != "" {
		spec.message += "（" + r.Field + "）"
	}
	enqueueOpsErrorLog(x.ops, creativeOpsEntry(uid, r, spec.status, spec.message))
	c.Status(http.StatusNoContent)
}

// The private gateway already records a rejected generation. Keep its actual
// phase, owner and upstream diagnostics instead of adding a second tool failure.
func markCreativeGatewayError(ctx context.Context, entry *service.OpsInsertErrorLogInput) {
	trace, _ := ctx.Value(creativeTraceKey{}).(*creativeTrace)
	if trace == nil {
		return
	}
	if entry.UserID == nil {
		entry.UserID = &trace.userID
	}
	entry.ErrorSource = "mcp"
	entry.ClientRequestID = creativeClientID(trace.report.Operation)
	if entry.RequestID == "" {
		entry.RequestID = "mcp_" + rand.Text()
	}
	entry.ErrorMessage = creativeDiagnostic(entry.ErrorMessage)
	report := trace.report
	report.Code = "gateway_error"
	entry.ErrorBody = creativeErrorBody(report, entry.ErrorMessage)
	entry.ClientIP = nil
}

func (x *Creative) toolFailure(c *gin.Context, uid int64, trace *creativeTrace, status int, msg string, err error) {
	if !trace.recorded {
		description := msg
		logStatus := status
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			description = "MCP 调用主站服务超时"
		case errors.Is(err, context.Canceled):
			description = "MCP 请求已取消"
		case msg == "余额不足" || strings.HasPrefix(msg, "余额不足，"):
			logStatus = http.StatusPaymentRequired
		}
		entry := creativeOpsEntry(uid, trace.report, logStatus, description)
		enqueueOpsErrorLog(x.ops, entry)
	}
	c.JSON(status, gin.H{"error": msg})
}

func (h *MediaHubRelayHandler) creativeTaskError(ctx context.Context, req mediahub.SettleRequest) *service.OpsInsertErrorLogInput {
	tool := "media_generate_image"
	if strings.Contains(req.InboundEndpoint, "/videos") {
		tool = "media_generate_video"
	}
	r := creation.ErrorReport{Code: "media_failed", Tool: tool, Task: req.TaskID, Operation: req.CreativeOperation, Model: req.Model}
	status, message := h.creativeFailure(ctx, req.APIKeyID, req.ResponseStatus, req.ErrorMessage, "")
	entry := creativeOpsEntry(req.UserID, r.Safe(), status, message)
	rejected := status == http.StatusBadRequest && req.ResponseStatus >= 200 && req.ResponseStatus < 300
	entry.APIKeyID, entry.GroupID = &req.APIKeyID, &req.GroupID
	if req.AccountID > 0 {
		entry.AccountID = &req.AccountID
	}
	entry.UpstreamEndpoint = req.UpstreamEndpoint
	if !rejected {
		entry.ErrorPhase, entry.ErrorOwner, entry.ErrorType = "upstream", "provider", "upstream_error"
		entry.IsBusinessLimited = false
		entry.Severity = classifyOpsSeverity(entry.ErrorType, status)
	}
	if rejected || (req.ResponseStatus >= 400 && req.ResponseStatus <= 599) {
		entry.UpstreamStatusCode = &req.ResponseStatus
	}
	if detail := creativeDiagnostic(req.ErrorMessage); detail != "" {
		entry.UpstreamErrorMessage = &detail
	}
	return entry
}

func (x *Creative) reportUnknown(ctx context.Context, uid int64, j creativeJob) {
	trace, _ := ctx.Value(creativeTraceKey{}).(*creativeTrace)
	if trace == nil || trace.recorded {
		return
	}
	r := creation.ErrorReport{Code: "acceptance_unknown", Tool: trace.report.Tool, Task: j.Task, Model: j.Model, Operation: j.Operation}
	entry := creativeOpsEntry(uid, r.Safe(), 502, "任务受理状态待核实，请保留操作编号，不要重复生成")
	entry.APIKeyID, entry.GroupID = &j.key, &j.group
	if j.account > 0 {
		entry.AccountID = &j.account
	}
	enqueueOpsErrorLog(x.ops, entry)
}
