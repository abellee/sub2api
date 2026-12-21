package handler

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestMediaGeminiInteractions_UsesMediaRelayAndPreservesParameters(t *testing.T) {
	gin.SetMode(gin.TestMode)
	body := `{"model":"gemini-nano-banana-3","input":[{"type":"text","text":"a red circle"}],"response_format":{"type":"image","image_size":"2K","background":"transparent"},"future_field":9007199254740993}`
	response := `{"id":"int_result","status":"completed","model":"gemini-nano-banana-3","steps":[],"usage":{"total_input_tokens":20,"total_output_tokens":1120}}`
	posts := 0
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts++
			raw, _ := io.ReadAll(r.Body)
			require.Equal(t, body, string(raw))
			require.Equal(t, "gemini-nano-banana-3-2k", r.Header.Get(mediahub.HeaderModel))
			require.Equal(t, "gemini-nano-banana-3", r.Header.Get(mediahub.HeaderRequestedModel))
			require.Equal(t, "gemini_interactions", r.Header.Get("X-Media-Protocol"))
			require.Equal(t, "2026-05-20", r.Header.Get("X-Media-Api-Revision"))
			require.Equal(t, "2", r.Header.Get(mediahub.HeaderUserID))
			require.Equal(t, "1045", r.Header.Get(mediahub.HeaderKeyID))
			require.Equal(t, "https://upstream.example", r.Header.Get(mediahub.HeaderUpstreamURL))
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{"task_id":"mtask_interactions"}`)
			return
		}
		require.Equal(t, "gemini_interactions", r.URL.Query().Get("response_format"))
		require.Equal(t, "true", r.URL.Query().Get("wait"))
		_, _ = io.WriteString(w, response)
	}))
	defer media.Close()
	bindings, err := mediahub.NewBindingStore(filepath.Join(t.TempDir(), "bindings.json"))
	require.NoError(t, err)
	require.NoError(t, bindings.Put(mediahub.Binding{GroupID: 97, SchemaID: "gemini-existing", Enabled: true}))
	relay := &MediaHubRelayHandler{bindings: bindings, cfg: MediaHubConfig{MediadBaseURL: media.URL, RelaySecret: "test", ForwardTimeout: 2 * time.Second}, client: media.Client(), accountResolver: geminiSizeResolver(t)}
	controller := &MediaHubController{bindings: bindings, relay: relay}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		gid := int64(97)
		c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 1045, UserID: 2, GroupID: &gid, Group: &service.Group{Platform: service.PlatformGemini, AllowImageGeneration: true}})
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
	})
	router.POST("/v1beta/interactions", func(c *gin.Context) { require.True(t, controller.TryGeminiInteractions(c)) })
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1beta/interactions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Api-Revision", "2026-05-20")
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, response, rec.Body.String())
	require.Equal(t, 1, posts)
	settled, err := mediaHubUsageResult(mediahub.SettleRequest{Model: "gemini-nano-banana-3", Usage: &mediahub.Usage{Unit: mediahub.UnitImage, Quantity: 2}, Parameters: map[string]any{"size": "2K"}})
	require.NoError(t, err)
	require.Equal(t, 2, settled.ImageCount)
	require.Equal(t, "2K", settled.ImageSize)
	require.True(t, settled.ImageEndpoint)
	settled, err = mediaHubUsageResult(mediahub.SettleRequest{Model: "gemini-nano-banana-3", Usage: &mediahub.Usage{Unit: mediahub.UnitImage, Quantity: 1}, Parameters: map[string]any{"size": "8K"}})
	require.NoError(t, err)
	require.Equal(t, "8K", settled.ImageSize)
}
