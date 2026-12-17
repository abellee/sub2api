//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGeminiImageModelBySize(t *testing.T) {
	const base = "gemini-nano-banana-3"
	account := geminiSignalTestAccount()
	account.Credentials["model_mapping"] = map[string]any{
		base: base, base + "-2k": base + "-2k", base + "-4k": base + "-4k", base + "-8k": base + "-8k",
		"fixed": "provider", "fixed-4k": "other", "foo": "foo", "foo-4k": "provider-4k",
		"wild-*": "wild-provider",
	}
	for _, tc := range []struct{ model, size, want string }{
		{base, "2k", base + "-2k"},
		{base, " 4K ", base + "-4k"},
		{base, "8K", base + "-8k"},
		{base, "1K", base},
		{base, "", base},
		{base, "auto", base},
		{base + "-2k", "4K", base + "-2k"},
		{"fixed", "4K", "provider"},
		{"foo", "4K", "provider-4k"},
		{"wild-model", "4K", "wild-provider"},
	} {
		require.Equal(t, tc.want, account.GetMappedImageModel(tc.model, tc.size), "%s / %s", tc.model, tc.size)
	}
	account.Platform = PlatformOpenAI
	require.Equal(t, base, account.GetMappedImageModel(base, "4K"))
	account = geminiSignalTestAccount()
	account.Credentials["model_mapping"] = map[string]any{base: base}
	require.Equal(t, base, account.GetMappedImageModel(base, "4K"))
}

func TestGeminiForwardNative_ImageSizeVariant(t *testing.T) {
	const base = "gemini-nano-banana-3"
	account := geminiSignalTestAccount()
	account.Credentials["model_mapping"] = map[string]any{base: base, base + "-4k": base + "-4k"}
	for _, action := range []string{"generateContent", "streamGenerateContent", "countTokens"} {
		t.Run(action, func(t *testing.T) {
			svc, upstream := newGeminiVertexAPIKeyTestService()
			c, _ := newGeminiNativeTestContext(t)
			body := []byte(`{"contents":[{"parts":[{"text":"draw"}]}],"generationConfig":{"imageConfig":{"imageSize":"4K"}}}`)
			stream := action == "streamGenerateContent"
			if stream {
				body = []byte(`{"contents":[{"parts":[{"text":"draw"}]}],"generation_config":{"image_config":{"image_size":"4K"}}}`)
			}
			result, err := svc.ForwardNative(context.Background(), c, account, base, action, stream, body)
			require.NoError(t, err)
			want := base + "-4k"
			if action == "countTokens" {
				want = base
			}
			require.Contains(t, upstream.lastReq.URL.Path, "/models/"+want+":"+action)
			require.Equal(t, base, result.Model)
			require.Equal(t, want, result.UpstreamModel)
		})
	}
}
