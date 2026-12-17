//go:build unit

package service

import (
	"bytes"
	"context"
	"mime/multipart"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func imageRouteTestExtra(mode string, rules ...any) map[string]any {
	return map[string]any{AccountExtraImageModelRouting: map[string]any{"mode": mode, "rules": rules}}
}

func TestImageModelRouting(t *testing.T) {
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"model_mapping": map[string]any{
		"draw": "draw", "draw-1k": "one", "draw-2k": "draw-2k", "draw-4k": "four", "draw-8k": "eight", "draw-2k-4k": "never",
		"fixed": "vendor", "fixed-4k": "never", "other-*": "normal", "other-model-4k": "never",
	}}}
	require.Equal(t, "draw", a.GetMappedImageModel("draw", "4K"))
	a.Extra = imageRouteTestExtra("auto")
	for _, tc := range []struct{ model, size, want string }{
		{"draw", "4k", "four"}, {"draw", "1024x512", "one"}, {"draw", "1536X1024", "draw-2k"},
		{"draw", "2160x3840", "four"}, {"draw", "7680x4320", "eight"}, {"draw", "8200x100", "draw"},
		{"draw", "auto", "draw"}, {"draw", "", "draw"}, {"draw", "3k", "draw"}, {"draw", "-1x80", "draw"},
		{"draw-2k", "4K", "draw-2k"}, {"fixed", "4K", "vendor"}, {"other-model", "4K", "normal"},
	} {
		require.Equal(t, tc.want, a.GetMappedImageModel(tc.model, tc.size), "%s %s", tc.model, tc.size)
	}
	a.Platform = PlatformGemini
	a.Extra = imageRouteTestExtra("off")
	require.Equal(t, "draw", a.GetMappedImageModel("draw", "4K"))
	a.Extra = imageRouteTestExtra("custom", map[string]any{"model": " fixed ", "size": " 4k ", "target": " provider/hd "})
	require.NoError(t, validateImageModelRouting(a.Extra))
	require.Equal(t, "provider/hd", a.GetMappedImageModel("fixed", "4K"))
	require.Equal(t, "vendor", a.GetMappedImageModel("fixed", "2K"))
	require.Equal(t, "draw", a.GetMappedImageModel("draw", "4K"))
	require.Equal(t, "vendor", a.GetMappedModel("fixed"))
}

func TestImageModelRoutingValidation(t *testing.T) {
	rule := map[string]any{"model": "draw", "size": "4K", "target": "vendor"}
	for _, extra := range []map[string]any{
		imageRouteTestExtra("unknown"), imageRouteTestExtra("custom"), imageRouteTestExtra("custom", nil),
		imageRouteTestExtra("custom", rule, map[string]any{"model": " draw", "size": "4k", "target": "duplicate"}),
		imageRouteTestExtra("custom", map[string]any{"model": "*", "size": "2K", "target": "bad"}),
		imageRouteTestExtra("custom", map[string]any{"model": "a", "size": "auto", "target": "bad"}),
		imageRouteTestExtra("custom", map[string]any{"model": "a", "size": "2K", "target": " "}),
	} {
		require.Error(t, validateImageModelRouting(extra))
	}
	for _, mode := range []string{"off", "auto"} {
		extra := imageRouteTestExtra(mode, rule)
		require.NoError(t, validateImageModelRouting(extra))
		require.NotContains(t, extra[AccountExtraImageModelRouting], "rules")
	}
}

func TestImageModelRoutingOpenAIForward(t *testing.T) {
	const base = "gpt-image-2"
	for _, tc := range []struct {
		name, mode, target, want string
		oauth                    bool
	}{
		{"missing suffix", "auto", "", base, false},
		{"listed suffix", "auto", "gpt-image-2-4k", "gpt-image-2-4k", false},
		{"custom name", "custom", "vendor-hd", "vendor-hd", false},
		{"OAuth", "custom", "gpt-image-2.5-flare", "gpt-image-2.5-flare", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(`{"model":"gpt-image-2","size":"3840x2160","prompt":"draw"}`)
			c, _ := newOpenAIImagesTestContext(t, body)
			upstream := &httpUpstreamRecorder{resp: openAIImagesJSONResponse()}
			svc := newOpenAIImagesTestService(upstream)
			parsed, err := svc.ParseOpenAIImagesRequest(c, body)
			require.NoError(t, err)
			a := newOpenAIImagesAPIKeyAccount()
			if tc.oauth {
				a = directImagesTestAccount()
			}
			mapping := map[string]any{base: base}
			if tc.mode == "auto" && tc.target != "" {
				mapping[base+"-4k"] = tc.target
			}
			a.Credentials["model_mapping"] = mapping
			a.Extra = imageRouteTestExtra(tc.mode, map[string]any{"model": base, "size": "4K", "target": tc.target})
			require.NoError(t, validateImageModelRouting(a.Extra))
			result, err := svc.ForwardImages(context.Background(), c, a, body, parsed, "")
			require.NoError(t, err)
			require.Equal(t, base, result.Model)
			require.Equal(t, tc.want, result.UpstreamModel)
			require.Equal(t, tc.want, gjson.GetBytes(upstream.lastBody, "model").String())
			require.Equal(t, "3840x2160", gjson.GetBytes(upstream.lastBody, "size").String())
		})
	}
}

func TestImageModelRoutingOpenAIEdit(t *testing.T) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	require.NoError(t, writer.WriteField("model", "gpt-image-2"))
	require.NoError(t, writer.WriteField("size", "2048x2048"))
	require.NoError(t, writer.WriteField("prompt", "edit"))
	part, err := writer.CreateFormFile("image", "source.png")
	require.NoError(t, err)
	_, err = part.Write([]byte("image-data"))
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	body := buf.Bytes()
	c, _ := newOpenAIImagesTestContext(t, body)
	c.Request.URL.Path = "/v1/images/edits"
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())
	upstream := &httpUpstreamRecorder{resp: openAIImagesJSONResponse()}
	svc := newOpenAIImagesTestService(upstream)
	parsed, err := svc.ParseOpenAIImagesRequest(c, body)
	require.NoError(t, err)
	a := newOpenAIImagesAPIKeyAccount()
	a.Extra = imageRouteTestExtra("custom", map[string]any{"model": "gpt-image-2", "size": "2K", "target": "vendor-edit"})
	_, err = svc.ForwardImages(context.Background(), c, a, body, parsed, "")
	require.NoError(t, err)
	sent := &OpenAIImagesRequest{}
	require.NoError(t, parseOpenAIImagesMultipartRequest(upstream.lastBody, upstream.lastReq.Header.Get("Content-Type"), sent))
	require.Equal(t, "vendor-edit", sent.Model)
	require.Equal(t, "2048x2048", sent.Size)
	require.Len(t, sent.Uploads, 1)
	require.Equal(t, "image-data", string(sent.Uploads[0].Data))
}

func TestImageModelRoutingGeminiWithoutSuffix(t *testing.T) {
	const base = "gemini-nano-banana-3"
	a := geminiSignalTestAccount()
	a.Credentials["model_mapping"] = map[string]any{base: base}
	svc, upstream := newGeminiVertexAPIKeyTestService()
	c, _ := newGeminiNativeTestContext(t)
	body := []byte(`{"contents":[{"parts":[{"text":"draw"}]}],"generationConfig":{"imageConfig":{"imageSize":"4K"}}}`)
	result, err := svc.ForwardNative(context.Background(), c, a, base, "generateContent", false, body)
	require.NoError(t, err)
	require.Contains(t, upstream.lastReq.URL.Path, "/models/"+base+":generateContent")
	require.Equal(t, base, result.UpstreamModel)
	require.Equal(t, "4K", result.ImageInputSize)
}
