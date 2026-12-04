//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const geminiResponsesCachedBody = `{"candidates":[{"content":{"role":"model","parts":[{"text":"hello"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":52248,"cachedContentTokenCount":43618,"candidatesTokenCount":1540,"thoughtsTokenCount":9881}}`

func geminiResponsesTerminal(t *testing.T, body string, stream bool) gjson.Result {
	t.Helper()
	if !stream {
		return gjson.Parse(body)
	}
	var terminal gjson.Result
	sequence := int64(-1)
	for _, line := range strings.Split(body, "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		event := gjson.Parse(strings.TrimPrefix(line, "data: "))
		require.Greater(t, event.Get("sequence_number").Int(), sequence)
		sequence = event.Get("sequence_number").Int()
		if event.Get("type").String() == "response.completed" {
			require.False(t, terminal.Exists(), "only one terminal response")
			terminal = event.Get("response")
		}
	}
	require.True(t, terminal.Exists(), body)
	require.NotContains(t, body, "[DONE]")
	return terminal
}

func TestGeminiForwardAsResponses_NativeCacheUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint("stream=", stream), func(t *testing.T) {
			response := geminiResponsesCachedBody
			if stream {
				response = "data: " + response + "\n\n"
			}
			upstream := &geminiCompatHTTPUpstreamStub{response: &http.Response{StatusCode: 200, Header: http.Header{"X-Request-Id": {"neon-native"}}, Body: io.NopCloser(strings.NewReader(response))}}
			svc := &GeminiMessagesCompatService{httpUpstream: upstream, cfg: &config.Config{}}
			account := &Account{ID: 1, Platform: PlatformGemini, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "test-key", "model_mapping": map[string]any{"neon-alias": "gemini-4-neon"}}}
			body := []byte(fmt.Sprintf(`{"model":"neon-alias","stream":%t,"max_output_tokens":64,"instructions":"Be brief","input":[{"role":"user","content":[{"type":"input_text","text":"hi"}]}]}`, stream))
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
			result, err := svc.ForwardAsResponses(c.Request.Context(), c, account, body)
			require.NoError(t, err)
			require.Equal(t, 1, upstream.calls)
			action := "generateContent"
			if stream {
				action = "streamGenerateContent"
			}
			require.Contains(t, upstream.lastReq.URL.Path, "/models/gemini-4-neon:"+action)
			require.Equal(t, "test-key", upstream.lastReq.Header.Get("x-goog-api-key"))
			require.Empty(t, upstream.lastReq.Header.Get("anthropic-version"))
			reqBody, err := io.ReadAll(upstream.lastReq.Body)
			require.NoError(t, err)
			require.Contains(t, string(reqBody), "Be brief")
			require.Equal(t, int64(64), gjson.GetBytes(reqBody, "generationConfig.maxOutputTokens").Int())
			require.NotNil(t, result)
			require.Equal(t, "neon-alias", result.Model)
			require.Equal(t, "gemini-4-neon", result.UpstreamModel)
			require.Equal(t, 8630, result.Usage.InputTokens)
			require.Equal(t, 43618, result.Usage.CacheReadInputTokens)
			require.Equal(t, 11421, result.Usage.OutputTokens)
			require.Equal(t, "neon-native", result.RequestID)
			terminal := geminiResponsesTerminal(t, rec.Body.String(), stream)
			require.Equal(t, "neon-alias", terminal.Get("model").String())
			require.Positive(t, terminal.Get("created_at").Int())
			require.Equal(t, int64(52248), terminal.Get("usage.input_tokens").Int())
			require.Equal(t, int64(43618), terminal.Get("usage.input_tokens_details.cached_tokens").Int())
			require.Equal(t, int64(11421), terminal.Get("usage.output_tokens").Int())
			require.Contains(t, terminal.Raw, "hello")
		})
	}
}

func TestGeminiForwardAsResponses_CustomToolRoundTrip(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint("stream=", stream), func(t *testing.T) {
			response := `{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"apply_patch","args":{"input":"patch text"}}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":20,"cachedContentTokenCount":12,"candidatesTokenCount":3}}`
			if stream {
				response = "data: " + response + "\n\n"
			}
			upstream := &geminiCompatHTTPUpstreamStub{response: &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(response))}}
			svc := &GeminiMessagesCompatService{httpUpstream: upstream, cfg: &config.Config{}}
			body := []byte(fmt.Sprintf(`{"model":"gemini-4-neon","stream":%t,"tools":[{"type":"custom","name":"apply_patch","format":{"type":"text"}}],"input":[{"type":"custom_tool_call","call_id":"call_previous","name":"apply_patch","input":"previous patch"},{"type":"custom_tool_call_output","call_id":"call_previous","output":"done"},{"role":"user","content":"again"}]}`, stream))
			rec := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(rec)
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
			result, err := svc.ForwardAsResponses(ctx.Request.Context(), ctx, geminiSameAccountRetryTestAccount(), body)
			require.NoError(t, err)
			require.Equal(t, 12, result.Usage.CacheReadInputTokens)
			terminal := geminiResponsesTerminal(t, rec.Body.String(), stream)
			require.Equal(t, "custom_tool_call", terminal.Get("output.0.type").String())
			require.Equal(t, "apply_patch", terminal.Get("output.0.name").String())
			require.Equal(t, "patch text", terminal.Get("output.0.input").String())
		})
	}
}

func TestGeminiForwardAsResponses_StreamFailureKeepsUsage(t *testing.T) {
	upstreamBody := "data: " + geminiResponsesCachedBody + "\n\n" + `data: {"error":{"code":503,"message":"upstream busy","status":"UNAVAILABLE"}}` + "\n\n"
	upstream := &geminiCompatHTTPUpstreamStub{response: &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(upstreamBody))}}
	svc := &GeminiMessagesCompatService{httpUpstream: upstream, cfg: &config.Config{}}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gemini-4-neon","stream":true,"input":"hi"}`))
	body, err := io.ReadAll(c.Request.Body)
	require.NoError(t, err)
	result, err := svc.ForwardAsResponses(context.Background(), c, geminiSameAccountRetryTestAccount(), body)
	require.Error(t, err)
	require.NotNil(t, result)
	require.Equal(t, 43618, result.Usage.CacheReadInputTokens)
	require.Contains(t, rec.Body.String(), "event: response.failed")
	require.NotContains(t, rec.Body.String(), "event: response.completed")
	var failed apicompat.ResponsesStreamEvent
	for _, line := range strings.Split(rec.Body.String(), "\n") {
		if strings.HasPrefix(line, "data: ") && strings.Contains(line, `"type":"response.failed"`) {
			require.NoError(t, json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &failed))
		}
	}
	require.NotNil(t, failed.Response)
	require.Equal(t, "gemini-4-neon", failed.Response.Model)
}
