package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var invalidField = regexp.MustCompile(`(?:additional properties |missing properties: )\["([a-zA-Z_][a-zA-Z0-9_]{0,47})"|(?:^| )/(?:properties/)?([a-zA-Z_][a-zA-Z0-9_]{0,47})(?:[:/ ])`)

// Schema errors occur before the tool handler runs, for JSON and SSE alike.
func (b bridge) reportInvalidCall(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		result, err := next(ctx, method, req)
		if call, ok := req.(*mcp.CallToolRequest); ok && err != nil && ctx.Err() == nil && call.Extra != nil && call.Params != nil {
			var args object
			_ = json.Unmarshal(call.Params.Arguments, &args)
			code, field := "invalid_arguments", ""
			if strings.Contains(err.Error(), "unknown tool") {
				code = "unknown_tool"
			} else if m := invalidField.FindStringSubmatch(err.Error()); m != nil {
				field = m[1] + m[2]
			}
			b.report(ctx, call.Extra.Header.Get("Authorization"), call.Params.Name, code, args, field)
			if call.Params.Name == "media_prepare_upload" && code == "invalid_arguments" {
				// The SDK error can echo the entire invalid argument.
				return toolError("上传授权参数有误。首次调用传 {}。授权时原样传入上传程序打印的 JSON，单个用 challenge，多个用 challenges 数组。每个编号是 64 位小写十六进制，不带 challenge= 前缀。"), nil
			}
		}
		return result, err
	}
}

// One bounded attempt. Never send an error about the reporting call itself.
func (b bridge) report(ctx context.Context, auth, tool, code string, args object, field string) {
	report := creation.ErrorReport{Code: code, Tool: tool, Field: field}
	report.Operation, _ = args["operation_id"].(string)
	report.Task, _ = args["task_id"].(string)
	report.Model, _ = args["model"].(string)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 1500*time.Millisecond)
	defer cancel()
	resp, err := b.post(ctx, auth, "report_error", report.Safe())
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode == http.StatusNoContent {
			return
		}
	}
	log.Printf("[creative-mcp] error report unavailable: %s", code)
}
