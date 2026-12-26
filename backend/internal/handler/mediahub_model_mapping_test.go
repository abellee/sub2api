package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestMediaRelaySendsMappedModelAndRetainsBillingModel(t *testing.T) {
	const requested = "seedance2.0-mini-480p-q1"
	const mapped = "seedance2.0-mini-q1-480p"
	body := `{"model":"` + requested + `","prompt":"ball","duration":4}`
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.Equal(t, "1159", r.Header.Get(mediahub.HeaderAccountID))
		require.Equal(t, mapped, r.Header.Get(mediahub.HeaderModel))
		require.Equal(t, requested, r.Header.Get(mediahub.HeaderRequestedModel))
		require.Equal(t, body, string(raw))
		if r.Header.Get(mediahub.HeaderIdempotencyKey) != "" {
			w.Header().Set(mediahub.HeaderAccountID, "344")
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{"task_id":"mtask_mapping","duplicated":true}`)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"task_id":"mtask_mapping"}`)
	}))
	defer media.Close()
	bindings, err := mediahub.NewBindingStore(filepath.Join(t.TempDir(), "bindings.json"))
	require.NoError(t, err)
	require.NoError(t, bindings.Put(mediahub.Binding{GroupID: 177, SchemaID: "video", Enabled: true}))
	account := mediaTestAccount("https://upstream.example", "fixture")
	account.Credentials["model_mapping"] = map[string]any{requested: mapped}
	relay := &MediaHubRelayHandler{
		bindings:        bindings,
		cfg:             MediaHubConfig{MediadBaseURL: media.URL, ForwardTimeout: time.Second},
		client:          media.Client(),
		accountResolver: func(context.Context, int64, string) *service.Account { return account },
	}
	for key, want := range map[string]int64{"": account.ID, "existing": 344} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		gid := int64(177)
		c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 7, GroupID: &gid})
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
		c.Request = httptest.NewRequest(http.MethodPost, "/media/video", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.Header.Set("X-Idempotency-Key", key)
		c.Request.Header.Set(mediahub.HeaderAccountID, "999")
		relay.Relay(c)
		require.Equal(t, http.StatusAccepted, w.Code, w.Body.String())
		require.Equal(t, want, c.GetInt64(opsAccountIDKey))
		require.Empty(t, w.Header().Get(mediahub.HeaderAccountID))
	}
}

func TestMediaImageModelRouting(t *testing.T) {
	const base = "draw"
	account := mediaTestAccount("https://upstream.example", "fixture")
	account.Extra = map[string]any{service.AccountExtraImageModelRouting: map[string]any{"mode": "custom", "rules": []any{
		map[string]any{"model": base, "size": "4K", "target": "vendor-hd"},
	}}}
	relay := &MediaHubRelayHandler{accountResolver: func(_ context.Context, _ int64, model string) *service.Account {
		require.Equal(t, base, model)
		return account
	}}
	for _, tc := range []struct{ platform, protocol, kind, body, want string }{
		{service.PlatformOpenAI, "openai", "image", `{"size":"3840x2160"}`, "vendor-hd"},
		{service.PlatformOpenAI, "openai", "image", `{"size":"auto"}`, base},
		{service.PlatformGrok, "grok_image", "image", `{"resolution":"4k"}`, "vendor-hd"},
		{service.PlatformOpenAI, "", "image", `{"resolution":"4K"}`, "vendor-hd"},
		{service.PlatformOpenAI, "", "video", `{"size":"4K","resolution":"4K"}`, base},
	} {
		account.Platform = tc.platform
		body := []byte(tc.body)
		size := mediaModelSize(mediahub.Binding{EstimateKind: tc.kind}, tc.protocol, body, mediaImageSize(tc.protocol, body))
		_, _, _, got := relay.resolveUpstream(context.Background(), 97, base, size)
		require.Equal(t, tc.want, got, tc.body)
	}
}

func mediaTestAccount(baseURL, key string) *service.Account {
	return &service.Account{ID: 1159, Type: service.AccountTypeAPIKey, Credentials: map[string]any{"base_url": baseURL, "api_key": key}}
}

func mediaTestResolver(baseURL, key string) func(context.Context, int64, string) *service.Account {
	return func(context.Context, int64, string) *service.Account { return mediaTestAccount(baseURL, key) }
}

func geminiSizeResolver(t *testing.T) func(context.Context, int64, string) *service.Account {
	t.Helper()
	const base = "gemini-nano-banana-3"
	account := mediaTestAccount("https://upstream.example", "supplier-key")
	account.Platform = service.PlatformGemini
	account.Credentials["model_mapping"] = map[string]any{
		base: base, base + "-2k": base + "-2k", base + "-4k": base + "-4k", base + "-8k": base + "-8k",
	}
	return func(_ context.Context, _ int64, model string) *service.Account {
		require.Equal(t, base, model)
		return account
	}
}

func TestMediaRelaySyncUsesSelectedAccount(t *testing.T) {
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(mediahub.HeaderAccountID) != "1159" {
			t.Error("client overrode original account")
		}
		w.Header().Set(mediahub.HeaderUsage, `{"quantity":1,"unit":"image"}`)
		_, _ = io.WriteString(w, `{"data":[]}`)
	}))
	defer media.Close()
	bindings, err := mediahub.NewBindingStore(filepath.Join(t.TempDir(), "bindings.json"))
	require.NoError(t, err)
	gid := int64(98)
	require.NoError(t, bindings.Put(mediahub.Binding{GroupID: gid, SchemaID: "image", Enabled: true}))
	var settled mediahub.SettleRequest
	h := &MediaHubRelayHandler{bindings: bindings, client: media.Client(), cfg: MediaHubConfig{MediadBaseURL: media.URL, ForwardTimeout: time.Second},
		accountResolver: mediaTestResolver("https://provider.example", "fixture"),
		billingSink:     mediaResultSinkFunc(func(req mediahub.SettleRequest) error { settled = req; return nil })}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 7, GroupID: &gid})
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
	c.Request = httptest.NewRequest(http.MethodPost, "/media/image", strings.NewReader(`{"model":"draw","n":3}`))
	c.Request.Header.Set(mediahub.HeaderAccountID, "344")
	h.Relay(c)
	require.Equal(t, 200, w.Code)
	require.Equal(t, int64(1159), settled.AccountID)
	result, err := mediaHubUsageResult(settled)
	require.NoError(t, err)
	require.Equal(t, 3, result.RequestedImageCount)
	require.Equal(t, 1, result.ImageCount)
}

func TestMediaImageSettlementCounts(t *testing.T) {
	for _, tc := range []struct {
		n    any
		want int
	}{{nil, 1}, {float64(2), 2}, {"3", 3}} {
		result, err := mediaHubUsageResult(mediahub.SettleRequest{Usage: &mediahub.Usage{Unit: mediahub.UnitImage, Quantity: 4}, Parameters: map[string]any{"n": tc.n}})
		require.NoError(t, err)
		require.Equal(t, tc.want, result.RequestedImageCount)
		require.Equal(t, 4, result.ImageCount)
	}
	result, err := mediaHubUsageResult(mediahub.SettleRequest{Usage: &mediahub.Usage{Unit: mediahub.UnitToken, Quantity: 100}, Parameters: map[string]any{"n": 2}})
	require.NoError(t, err)
	require.Zero(t, result.RequestedImageCount)
}
