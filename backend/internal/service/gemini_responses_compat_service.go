package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/gin-gonic/gin"
)

// ForwardAsResponses shares Gemini's native forwarding and usage accounting with Chat Completions.
func (s *GeminiMessagesCompatService) ForwardAsResponses(ctx context.Context, c *gin.Context, account *Account, body []byte) (*ForwardResult, error) {
	start := time.Now()
	result, err := s.forwardGeminiResponses(ctx, c, account, body, start)
	observeGameplayForwardResult(c, account, start, result, err)
	return result, err
}

func (s *GeminiMessagesCompatService) forwardGeminiResponses(ctx context.Context, c *gin.Context, account *Account, body []byte, start time.Time) (*ForwardResult, error) {
	body, _, err := normalizeOpenAIResponsesLegacyIngressWithConfig(s.cfg, body)
	if err != nil {
		return nil, s.writeChatCompletionsError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
	}
	body, mapping, err := adaptResponsesClientToolsForAnthropic(body)
	if err != nil {
		return nil, s.writeChatCompletionsError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
	}
	var request apicompat.ResponsesRequest
	if err := json.Unmarshal(body, &request); err != nil {
		return nil, s.writeChatCompletionsError(c, http.StatusBadRequest, "invalid_request_error", "Failed to parse request body")
	}
	if strings.TrimSpace(request.Model) == "" {
		return nil, s.writeChatCompletionsError(c, http.StatusBadRequest, "invalid_request_error", "model is required")
	}
	anthropicRequest, err := apicompat.ResponsesToAnthropicRequest(&request)
	if err != nil {
		return nil, s.writeChatCompletionsError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
	}
	claudeBody, err := json.Marshal(anthropicRequest)
	if err != nil {
		return nil, fmt.Errorf("marshal responses compat request: %w", err)
	}
	return s.forwardClaudeBodyAsOpenAICompat(ctx, c, account, claudeBody, nil, request.Model, request.Stream, true, start, &mapping)
}

func writeGeminiOpenAIResponse(c *gin.Context, response *apicompat.ResponsesResponse, model string, mapping *apicompat.ResponsesClientToolMapping) error {
	if mapping == nil {
		c.JSON(http.StatusOK, apicompat.ResponsesToChatCompletions(response, model))
		return nil
	}
	body, err := json.Marshal(response)
	if err != nil {
		return err
	}
	body, _, err = apicompat.RestoreResponsesClientToolPayload(body, *mapping)
	if err != nil {
		return fmt.Errorf("restore responses client tools: %w", err)
	}
	c.Writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	c.Data(http.StatusOK, "application/json; charset=utf-8", body)
	return nil
}
