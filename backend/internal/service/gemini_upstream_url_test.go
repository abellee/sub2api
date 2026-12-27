package service

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildGeminiAIStudioModelActionURL(t *testing.T) {
	const base = "https://generativelanguage.googleapis.com"

	got, err := buildGeminiAIStudioModelActionURL(base, "gemini-2.5-pro", "generateContent", false)
	require.NoError(t, err)
	require.Equal(t, base+"/v1beta/models/gemini-2.5-pro:generateContent", got)

	got, err = buildGeminiAIStudioModelActionURL(base+"/", " gemini-2.5-flash ", "streamGenerateContent", true)
	require.NoError(t, err)
	require.Equal(t, base+"/v1beta/models/gemini-2.5-flash:streamGenerateContent?alt=sse", got)

	got, err = buildGeminiAIStudioModelActionURL(base, "gemini-2.5-pro", "countTokens", false)
	require.NoError(t, err)
	require.Equal(t, base+"/v1beta/models/gemini-2.5-pro:countTokens", got)
}

func TestBuildGeminiAIStudioModelActionURL_ChineseModel(t *testing.T) {
	const model = "按次Gemini-4-neon"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1beta/models/"+model+":streamGenerateContent", r.URL.Path)
		assert.Equal(t, "/v1beta/models/"+url.PathEscape(model)+":streamGenerateContent?alt=sse", r.RequestURI)
		assert.Equal(t, "sse", r.URL.Query().Get("alt"))
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	require.True(t, IsSafeGeminiModelPathSegment(model))
	endpoint, err := buildGeminiAIStudioModelActionURL(server.URL, model, "streamGenerateContent", true)
	require.NoError(t, err)
	req, err := http.NewRequest(http.MethodPost, endpoint, nil)
	require.NoError(t, err)
	resp, err := server.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestGeminiPrefixedUpstreamModel(t *testing.T) {
	for _, model := range []string{"[AIS]gemini-4-neon", "[官逆]gemini-4-carbon", "[AsF]Gemini3.8flash", "抗截断/gemini-4-hydrogen"} {
		t.Run(model, func(t *testing.T) {
			require.False(t, IsSafeGeminiModelPathSegment(model))
			_, err := buildGeminiModelActionURL("https://example.com", model, "generateContent", false, false)
			require.Error(t, err)

			endpoint, err := buildGeminiModelActionURL("https://example.com", model, "streamGenerateContent", true, true)
			require.NoError(t, err)
			req, err := http.NewRequest(http.MethodPost, endpoint, nil)
			require.NoError(t, err)
			require.Equal(t, "/v1beta/models/"+url.PathEscape(model)+":streamGenerateContent?alt=sse", req.URL.RequestURI())
		})
	}
}

// TestBuildGeminiAIStudioModelActionURLRejectsNonConformingModel 锁定不变式：
// 模型名来自客户端（native 路由的 URL 片段 / compat 路由的请求体），
// 只有合规的路径片段才允许拼进上游 URL。
func TestBuildGeminiAIStudioModelActionURLRejectsNonConformingModel(t *testing.T) {
	const base = "https://generativelanguage.googleapis.com"

	for _, model := range []string{
		"../../x/y",
		"..",
		".",
		"gemini-2.5-pro/../../x",
		`..\..\x`,
		"gemini-2.5-pro?a=b",
		"gemini-2.5-pro#frag",
		"gemini-2.5-pro%2f..",
		"gemini 2.5 pro",
		"gemini\x00pro",
		"gemini-2.5-pro@001",
		"gemini~pro",
		"models/gemini-2.5-pro",
		"/gemini", "线路/", "线路//gemini", "线路/..", "../gemini",
		"线路 /gemini", "线路/ gemini", "线路/gemini:countTokens",
		"[]gemini", "[线路]", "[线路]..", "[线路]gemini/extra", "[线路]gemini%2fextra",
		"[线路]gemini?key=x", "[线路]gemini#frag", "[线路]gemini\nextra",
		"[线路]" + strings.Repeat("a", maxUpstreamPathSegmentLen),
		"...",
		"",
		"   ",
		"按次Gemini/../neon",
		`按次Gemini\neon`,
		"按次Gemini?key=x",
		"按次Gemini#fragment",
		"按次Gemini%2fneon",
		"按次Gemini∕neon",
		"按次Gemini／neon",
		"按次Gemini\x00neon",
		"按次Gemini\nneon",
		"按次Gemini\u200bneon",
		"按次Gemini\u202eneon",
		"按次Gemini neon",
		"按次Gemini\u00a0neon",
		"按次Gemini:",
		"按次Gemini\xff",
		strings.Repeat("中", maxUpstreamPathSegmentLen/3+1),
	} {
		t.Run("model_"+model, func(t *testing.T) {
			_, err := buildGeminiAIStudioModelActionURL(base, model, "generateContent", false)
			require.Error(t, err, "model %q must be rejected", model)
			_, err = buildGeminiModelActionURL(base, model, "generateContent", false, true)
			require.Error(t, err, "mapped model %q must be rejected", model)
			require.False(t, IsSafeGeminiModelPathSegment(model))
		})
	}

	// action 只允许已知取值，避免未来把可变字符串拼进 path。
	_, err := buildGeminiAIStudioModelActionURL(base, "gemini-2.5-pro", "deleteModel", false)
	require.Error(t, err)

	_, err = buildGeminiAIStudioModelActionURL("", "gemini-2.5-pro", "generateContent", false)
	require.Error(t, err)
}
