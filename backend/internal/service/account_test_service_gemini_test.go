//go:build unit

package service

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAccountTestService_GeminiChineseModelMapping(t *testing.T) {
	for _, tc := range []struct{ requested, pattern, target string }{
		{"gemini-4-neon", "gemini-4-neon", "按次Gemini-4-neon"},
		{"gemini-4-neon", "gemini-*", "[官逆]gemini-4-neon"},
		{"抗截断/gemini-4-neon", "抗截断/gemini-4-neon", "抗截断/gemini-4-neon"},
	} {
		t.Run(tc.target, func(t *testing.T) {
			ctx, recorder := newTestContext()
			upstream := &queuedHTTPUpstream{responses: []*http.Response{
				newJSONResponse(http.StatusOK, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"ok\"}]}}]}\n\ndata: [DONE]\n\n"),
			}}
			svc := &AccountTestService{cfg: &config.Config{}, httpUpstream: upstream}
			account := &Account{
				Platform: PlatformGemini,
				Type:     AccountTypeAPIKey,
				Credentials: map[string]any{
					"api_key":  "test-key",
					"base_url": "https://upstream.example",
					"model_mapping": map[string]any{
						tc.pattern: tc.target,
					},
				},
			}

			err := svc.testGeminiAccountConnection(ctx, account, tc.requested, "hi")
			require.NoError(t, err)
			require.Len(t, upstream.requests, 1)
			require.Equal(t, "/v1beta/models/"+url.PathEscape(tc.target)+":streamGenerateContent?alt=sse", upstream.requests[0].URL.RequestURI())
			require.Equal(t, "test-key", upstream.requests[0].Header.Get("x-goog-api-key"))
			require.Contains(t, recorder.Body.String(), `"type":"test_complete"`)
		})
	}
}

func TestCreateGeminiTestPayload_ImageModel(t *testing.T) {
	t.Parallel()

	payload := createGeminiTestPayload("gemini-2.5-flash-image", "draw a tiny robot")

	var parsed struct {
		Contents []struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"contents"`
		GenerationConfig struct {
			ResponseModalities []string `json:"responseModalities"`
			ImageConfig        struct {
				AspectRatio string `json:"aspectRatio"`
			} `json:"imageConfig"`
		} `json:"generationConfig"`
	}

	require.NoError(t, json.Unmarshal(payload, &parsed))
	require.Len(t, parsed.Contents, 1)
	require.Len(t, parsed.Contents[0].Parts, 1)
	require.Equal(t, "draw a tiny robot", parsed.Contents[0].Parts[0].Text)
	require.Equal(t, []string{"TEXT", "IMAGE"}, parsed.GenerationConfig.ResponseModalities)
	require.Equal(t, "1:1", parsed.GenerationConfig.ImageConfig.AspectRatio)
}

func TestProcessGeminiStream_EmitsImageEvent(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	ctx, recorder := newTestContext()
	svc := &AccountTestService{}

	stream := strings.NewReader("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"ok\"},{\"inlineData\":{\"mimeType\":\"image/png\",\"data\":\"QUJD\"}}]}}]}\n\ndata: [DONE]\n\n")

	err := svc.processGeminiStream(ctx, stream)
	require.NoError(t, err)

	body := recorder.Body.String()
	require.Contains(t, body, "\"type\":\"content\"")
	require.Contains(t, body, "\"text\":\"ok\"")
	require.Contains(t, body, "\"type\":\"image\"")
	require.Contains(t, body, "\"image_url\":\"data:image/png;base64,QUJD\"")
	require.Contains(t, body, "\"mime_type\":\"image/png\"")
}

func TestGeminiDefaultTestModel(t *testing.T) {
	t.Parallel()

	googleOne := &Account{Platform: PlatformGemini, Type: AccountTypeOAuth, Credentials: map[string]any{"oauth_type": "google_one"}}
	require.Equal(t, geminicli.GoogleOneModels[0].ID, geminiDefaultTestModel(googleOne))
	require.Contains(t, googleOne.GetModelMapping(), geminiDefaultTestModel(googleOne))

	apiKey := &Account{Platform: PlatformGemini, Type: AccountTypeAPIKey}
	require.Equal(t, geminicli.DefaultTestModel, geminiDefaultTestModel(apiKey))
}
