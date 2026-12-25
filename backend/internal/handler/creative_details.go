package handler

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Read only the public, settled response. The file links remain usable even
// when the optional provider metadata has already expired.
func creativeDetails(ctx context.Context, h *MediaHubRelayHandler, in mediahub.ForwardInput, j creativeJob) gin.H {
	in.ClientQuery = "content"
	in.ResultFormat = "openai_url"
	if creation.IsVideo(j.Kind) {
		in.ResultFormat = "grok_video"
	} else if strings.Contains(j.schema, "gemini") || strings.HasPrefix(j.Model, "gemini-") {
		in.ResultFormat = "gemini"
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r, err := mediahub.ForwardTaskStatus(ctx, h.client, in, j.Task)
	if err != nil || r.StatusCode != http.StatusOK {
		return nil
	}
	return creativePublicFields(r.Body)
}
func creativePublicFields(body []byte) gin.H {
	out := gin.H{}
	for _, k := range []string{"size", "quality", "background", "output_format"} {
		if v := gjson.GetBytes(body, k); v.Type == gjson.String && len(v.Str) < 64 {
			out[k] = v.Str
		}
	}
	if v := gjson.GetBytes(body, "video.duration"); v.Type == gjson.Number {
		out["duration_seconds"] = v.Float()
	}
	usage := gin.H{}
	for _, k := range []string{"usage.input_tokens", "usage.output_tokens", "usage.total_tokens", "usageMetadata.promptTokenCount", "usageMetadata.candidatesTokenCount", "usageMetadata.totalTokenCount"} {
		if v := gjson.GetBytes(body, k); v.Type == gjson.Number {
			usage[strings.Split(k, ".")[1]] = v.Int()
		}
	}
	if len(usage) > 0 {
		out["usage"] = usage
	}
	for key, path := range map[string]string{"revised_prompts": "data.#.revised_prompt", "texts": "candidates.#.content.parts"} {
		var texts []string
		remaining := 64000
		appendText := func(v gjson.Result) {
			if v.Type == gjson.String && v.Str != "" && remaining > 0 {
				r := []rune(v.Str)
				n := min(len(r), remaining)
				texts = append(texts, string(r[:n]))
				remaining -= n
			}
		}
		for _, v := range gjson.GetBytes(body, path).Array() {
			if v.IsArray() {
				for _, part := range v.Array() {
					if !part.Get("thought").Bool() {
						appendText(part.Get("text"))
					}
				}
			} else {
				appendText(v)
			}
		}
		if len(texts) > 0 {
			out[key] = texts
		}
	}
	return out
}

const creativeFailureFallback = "生成失败，请保留任务编号并查看任务日志"

// The public state may only say "upstream HTTP 400". Fetch the signed error
// context on failure, using the same task identity as the status request.
func (h *MediaHubRelayHandler) creativeTaskMessage(ctx context.Context, in mediahub.ForwardInput, id string, state []byte) string {
	status, body := h.taskFailureContext(nil, ctx, in, id, state)
	message := mediaTaskErrorMessage(body)
	if message == "" {
		for _, field := range []string{"detail", "error_message", "error"} {
			if v := gjson.GetBytes(body, field); v.Type == gjson.String && v.Str != "" {
				message = v.Str
				break
			}
		}
	}
	summary := gjson.GetBytes(state, "error_message").String()
	if message == "" {
		message = summary
	}
	_, public := h.creativeFailure(ctx, in.KeyID, status, message, summary)
	return public
}

func (h *MediaHubRelayHandler) creativeFailure(ctx context.Context, keyID int64, upstream int, message, summary string) (int, string) {
	status := upstream
	if status < 400 || status > 599 {
		status = http.StatusBadGateway
	}
	platform := service.PlatformOpenAI
	if h.oai != nil && h.oai.errorPassthroughService != nil && h.oai.apiKeyService != nil {
		key, err := h.oai.apiKeyService.GetByID(ctx, keyID)
		if err != nil || key == nil || key.Group == nil {
			return status, creativeFailureFallback
		}
		platform = key.Group.Platform
	}
	// The callback can append private details of a failed reference conversion.
	message, _, _ = strings.Cut(message, " (creative fallback: ")
	if strings.TrimSpace(summary) == "" || strings.HasPrefix(summary, "upstream HTTP ") {
		summary = creativeFailureFallback
	}
	status, public, _ := h.resolveTaskFailure(nil, platform, upstream, message, status, summary)
	return status, creativeSensitive.ReplaceAllString(public, "[redacted]")
}
