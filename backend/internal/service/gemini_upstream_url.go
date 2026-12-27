package service

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"
)

// geminiAIStudioActions 是允许出现在上游 URL 里的 action 集合，与 ForwardNative
// 的入站校验保持一致，同时避免 compat 侧把可变字符串直接拼进 path。
var geminiAIStudioActions = map[string]struct{}{
	"generateContent":       {},
	"streamGenerateContent": {},
	"countTokens":           {},
}

// 保留映射命中标记，原名映射到自身也属于账号配置的上游模型。
func resolveGeminiUpstreamModel(account *Account, requested string) (string, bool) {
	if account.Type == AccountTypeAPIKey || account.Type == AccountTypeServiceAccount {
		return account.ResolveMappedModel(requested)
	}
	return requested, false
}

func buildGeminiAIStudioModelActionURL(baseURL, model, action string, stream bool) (string, error) {
	return buildGeminiModelActionURL(baseURL, model, action, stream, false)
}

// 只有 API Key 账号测试和账号映射选出的模型允许带线路前缀。
func buildGeminiModelActionURL(baseURL, model, action string, stream, allowPrefix bool) (string, error) {
	trimmedBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmedBase == "" {
		return "", errors.New("gemini base url is required")
	}
	trimmedModel := strings.TrimSpace(model)
	if trimmedModel == "" {
		return "", errors.New("gemini model is required")
	}
	if !validGeminiModelName(trimmedModel, allowPrefix) {
		return "", errors.New("invalid gemini model for upstream url path")
	}
	trimmedAction := strings.TrimSpace(action)
	if _, ok := geminiAIStudioActions[trimmedAction]; !ok {
		return "", fmt.Errorf("unsupported gemini action: %s", trimmedAction)
	}

	// 整个模型名作为一个路径段编码，保留前缀中的斜杠为 %2F。
	fullURL := fmt.Sprintf("%s/v1beta/models/%s:%s", trimmedBase, url.PathEscape(trimmedModel), trimmedAction)
	if stream {
		fullURL += "?alt=sse"
	}
	return fullURL, nil
}

// IsSafeGeminiModelPathSegment 供 handler 层在解析出 URL 里的模型名后立刻校验，
// 让客户端拿到明确的 400，而不是等到构造上游请求时才报错。
func IsSafeGeminiModelPathSegment(model string) bool {
	return validGeminiModelName(strings.TrimSpace(model), false)
}

func validGeminiModelName(model string, allowPrefix bool) bool {
	if len(model) > maxUpstreamPathSegmentLen {
		return false
	}
	if allowPrefix {
		if rest, ok := strings.CutPrefix(model, "["); ok {
			label, name, found := strings.Cut(rest, "]")
			return found && validGeminiModelPart(label) && validGeminiModelPart(name)
		}
		if label, name, ok := strings.Cut(model, "/"); ok {
			return !strings.EqualFold(label, "models") && validGeminiModelPart(label) && validGeminiModelPart(name)
		}
	}
	return validGeminiModelPart(model)
}

func validGeminiModelPart(model string) bool {
	if strings.Trim(model, ".") == "" {
		return false
	}
	// 上游自定义模型名可能含中文；只放行文字、数字和原有标点，避免改变 URL 结构。
	for _, r := range model {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' && r != '.' {
			return false
		}
	}
	return true
}
