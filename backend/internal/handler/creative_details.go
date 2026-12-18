package handler

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/creation"
	"github.com/Wei-Shaw/sub2api/internal/mediahub"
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

// Never return provider messages verbatim. They can contain private input URLs.
func creativeFailure(message string) string {
	m := strings.ToLower(message)
	switch {
	case strings.Contains(m, "content_policy") || strings.Contains(m, "moderation"):
		return "内容未通过审核，请调整提示词或素材"
	case strings.Contains(m, "invalid_image") || strings.Contains(m, "reference"):
		return "参考素材无法使用，请检查格式、大小和有效期"
	case strings.Contains(m, "invalid_value") || strings.Contains(m, "resolution"):
		return "生成参数不符合模型要求，请检查规格和画幅"
	case strings.Contains(m, "rate_limit") || strings.Contains(m, "busy"):
		return "生成服务繁忙，请稍后再试"
	default:
		return "生成失败，请保留任务编号并查看任务日志"
	}
}
