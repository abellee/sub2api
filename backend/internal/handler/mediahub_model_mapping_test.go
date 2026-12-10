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
		require.Equal(t, mapped, r.Header.Get(mediahub.HeaderModel))
		require.Equal(t, requested, r.Header.Get(mediahub.HeaderRequestedModel))
		require.Equal(t, body, string(raw))
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"task_id":"mtask_mapping"}`)
	}))
	defer media.Close()
	bindings, err := mediahub.NewBindingStore(filepath.Join(t.TempDir(), "bindings.json"))
	require.NoError(t, err)
	require.NoError(t, bindings.Put(mediahub.Binding{GroupID: 177, SchemaID: "video", Enabled: true}))
	account := &service.Account{Credentials: map[string]any{"model_mapping": map[string]any{requested: mapped}}}
	relay := &MediaHubRelayHandler{
		bindings: bindings,
		cfg:      MediaHubConfig{MediadBaseURL: media.URL, ForwardTimeout: time.Second},
		client:   media.Client(),
		upstreamResolver: func(_ int64, model string) (string, string, string) {
			return "https://upstream.example", "fixture", account.GetMappedModel(model)
		},
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	gid := int64(177)
	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 7, GroupID: &gid})
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
	c.Request = httptest.NewRequest(http.MethodPost, "/media/video", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	relay.Relay(c)
	require.Equal(t, http.StatusAccepted, w.Code, w.Body.String())
}
