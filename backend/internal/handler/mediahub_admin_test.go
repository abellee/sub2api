package handler

import (
	"context"
	"encoding/json"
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
	"github.com/tidwall/gjson"
)

func TestMediaArchiveLinksAdminOnly(t *testing.T) {
	ctx := context.Background()
	links, db := mediaLinkFixture(t)
	req := mediahub.SettleRequest{UserID: 2, APIKeyID: 2, TaskID: "mtask_late", Files: []mediahub.ResultFile{{ID: "f0000", Remote: true, ContentType: "video/mp4", DownloadURL: "https://media.example/before"}}}
	require.NoError(t, links.Prepare(ctx, req, "https://media.example"))
	req.VideoSources = map[string]string{"f0000": "https://up.example/video?original=true"}
	req.Files[0].DownloadURL = "https://r2.example/video"
	require.NoError(t, links.Prepare(ctx, req, "https://media.example"))
	items, err := links.List(ctx, 2, req.TaskID)
	require.NoError(t, err)
	require.Empty(t, items)
	require.NoError(t, links.MarkReady(ctx, 2, req.TaskID))
	items, err = links.List(ctx, 2, req.TaskID)
	require.NoError(t, err)
	require.Len(t, items, 1)
	raw, err := json.Marshal(items)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "up.example")
	require.Contains(t, string(raw), "r2.example")
	router := gin.New()
	h := MediaHubController{links: links}
	h.RegisterAdmin(router.Group("/admin"))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/admin/media-service/records?user_id=2", nil))
	require.Equal(t, 200, w.Code)
	require.Equal(t, req.VideoSources["f0000"], gjson.Get(w.Body.String(), "data.records.0.upstream_url").String())
	require.Equal(t, req.Files[0].DownloadURL, gjson.Get(w.Body.String(), "data.records.0.download_url").String())
	_, err = db.Exec(`CREATE TABLE r2_uploads (id text PRIMARY KEY,owner_id text,delete_at timestamp,finished_at timestamp);INSERT INTO r2_uploads VALUES ('media:mtask_late:f0000','media:2',NULL,CURRENT_TIMESTAMP)`)
	require.NoError(t, err)
	require.NoError(t, links.MarkUserDeleted(ctx, 2, items[0]))
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM r2_uploads WHERE delete_at IS NOT NULL").Scan(&count))
	require.Equal(t, 1, count)
}

func TestMediaAdminShouling(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/management/shouling" || r.Header.Get("Authorization") != "Bearer management-private" || gjson.GetBytes(b, "credential").String() != "server-private" || gjson.GetBytes(b, "action").String() != "enable" {
			t.Error("invalid management request")
		}
		io.WriteString(w, `{"error":"","secret":"private"}`)
	}))
	defer upstream.Close()
	root := t.TempDir()
	defaults := DefaultMediaHubSettings()
	defaults.Enabled = true
	defaults.MediadBaseURL = upstream.URL
	defaults.ManagementToken = "management-private"
	defaults.RelaySecret = "relay-private"
	defaults.CallbackSecret = "callback-private"
	defaults.StorePath = filepath.Join(root, "bindings.json")
	h, err := NewMediaHubController(filepath.Join(root, "settings.json"), defaults, &OpenAIGatewayHandler{})
	require.NoError(t, err)
	h.relay.settlementAccount = func(_ context.Context, id, _ int64, _, _ string) (*service.Account, error) {
		if id != 2 {
			return mediaTestAccount("https://example.org", "other-private"), nil
		}
		return mediaTestAccount("https://shoulingai.du4s.com/", "server-private"), nil
	}
	router := gin.New()
	h.RegisterAdmin(router.Group("/admin"))
	for path, status := range map[string]int{"shouling/2/enable": 200, "shouling/3/enable": 400, "shouling/2/update": 400, "agent/shouling": 404} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("POST", "/admin/media-service/"+path, strings.NewReader(`{"credential":"browser-private"}`)))
		require.Equal(t, status, w.Code)
		require.NotContains(t, w.Body.String(), "首领")
		require.NotContains(t, w.Body.String(), "private")
	}
}

func TestMediaAdminManualSettlement(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer management-private" {
			t.Error("missing management token")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /management/tasks/issues":
			if r.URL.RawQuery != "kind=timeout&page=1&q=video" {
				t.Error(r.URL.RawQuery)
			}
			io.WriteString(w, `{"tasks":[]}`)
		case "POST /management/tasks/mtask_late/settle":
			b, _ := io.ReadAll(r.Body)
			data := gjson.ParseBytes(b)
			if data.Get("admin_id").Int() != 2 || data.Get("seconds").Int() != 13 || strings.Contains(string(b), "browser") {
				t.Errorf("untrusted input: %s", b)
			}
			if !data.Get("base").Exists() {
				io.WriteString(w, `{"outcome":"connection","account_id":1159}`)
				return
			}
			if data.Get("base").String() != "https://provider.example" || data.Get("credential").String() != "provider-private" {
				t.Error("bad provider lookup")
			}
			io.WriteString(w, `{"outcome":"started","credential":"provider-private"}`)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	defer upstream.Close()
	root := t.TempDir()
	defaults := DefaultMediaHubSettings()
	defaults.Enabled = true
	defaults.MediadBaseURL = upstream.URL
	defaults.ManagementToken = "management-private"
	defaults.RelaySecret = "relay-private"
	defaults.CallbackSecret = "callback-private"
	defaults.StorePath = filepath.Join(root, "bindings.json")
	h, err := NewMediaHubController(filepath.Join(root, "settings.json"), defaults, &OpenAIGatewayHandler{})
	require.NoError(t, err)
	h.relay.settlementAccount = func(_ context.Context, accountID, group int64, taskID, fingerprint string) (*service.Account, error) {
		require.Equal(t, int64(1159), accountID)
		require.Equal(t, "mtask_late", taskID)
		return mediaTestAccount("https://provider.example", "provider-private"), nil
	}
	router := gin.New()
	h.RegisterAdmin(router.Group("/admin", func(c *gin.Context) {
		if c.GetHeader("Authorization") != "admin" {
			c.AbortWithStatus(401)
			return
		}
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
	}))
	request := func(method, path, body, auth string, code int) string {
		r := httptest.NewRequest(method, "/admin/media-service/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", auth)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		require.Equal(t, code, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "private")
		return w.Body.String()
	}
	path := "tasks/mtask_late/settle"
	request("POST", path, "{}", "", 401)
	request("POST", "agent/"+path, "{}", "admin", 404)
	request("GET", "agent/tasks/issues?kind=timeout&q=video&page=1&base=browser", "", "admin", 200)
	raw := request("POST", path, `{"admin_id":9,"account_id":344,"base":"browser","credential":"browser","seconds":13}`, "admin", 200)
	require.Equal(t, "started", gjson.Get(raw, "data.outcome").String())
}

func TestMediaAdminSyncWaitAppliesAfterRestart(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "settings.json")
	defaults := DefaultMediaHubSettings()
	defaults.Enabled = true
	defaults.MediadBaseURL = "http://media.example"
	defaults.RelaySecret = "relay-private"
	defaults.CallbackSecret = "callback-private"
	defaults.StorePath = filepath.Join(root, "bindings.json")
	h, err := NewMediaHubController(path, defaults, &OpenAIGatewayHandler{})
	require.NoError(t, err)
	require.Equal(t, 90*time.Second, h.relay.cfg.SyncWait)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPut, "/admin/media-service/config", strings.NewReader(`{"sync_wait_seconds":180}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h.putConfig(c)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, int64(180), gjson.Get(w.Body.String(), "data.settings.sync_wait_seconds").Int())
	require.True(t, gjson.Get(w.Body.String(), "data.restart_required").Bool())
	require.Equal(t, 90*time.Second, h.relay.cfg.SyncWait)
	restarted, err := NewMediaHubController(path, defaults, &OpenAIGatewayHandler{})
	require.NoError(t, err)
	require.Equal(t, 180*time.Second, restarted.relay.cfg.SyncWait)
}

func TestMediaAdminConfigAndAgent(t *testing.T) {
	var calls int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer management-private" {
			t.Error("missing management token")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"schemas":[]}`))
	}))
	defer upstream.Close()
	root := t.TempDir()
	defaults := DefaultMediaHubSettings()
	defaults.Enabled = false
	defaults.MediadBaseURL = upstream.URL
	defaults.ManagementToken = "management-private"
	defaults.RelaySecret = "relay-private"
	defaults.CallbackSecret = "callback-private"
	defaults.StorePath = filepath.Join(root, "bindings.json")

	h, err := NewMediaHubController(filepath.Join(root, "settings.json"), defaults, nil)
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	admin := router.Group("/admin", func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer admin" {
			c.AbortWithStatus(401)
		}
	})
	h.RegisterAdmin(admin)
	request := func(method, path, body, auth string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", auth)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	if w := request("GET", "/admin/media-service/config", "", ""); w.Code != 401 {
		t.Fatal("unauthenticated configuration read", w.Code)
	}
	if w := request("GET", "/admin/media-service/config", "", "Bearer admin"); w.Code != 200 || strings.Contains(w.Body.String(), "-private") {
		t.Fatal("secret exposed or get failed", w.Body.String())
	}
	if w := request("PUT", "/admin/media-service/config", `{"management_token":"","forward_timeout_seconds":300}`, "Bearer admin"); w.Code != 200 || !strings.Contains(w.Body.String(), `"restart_required":true`) {
		t.Fatal(w.Body.String())
	}
	if w := request("GET", "/admin/media-service/agent/schemas", "", "Bearer admin"); w.Code != 200 || calls != 1 {
		t.Fatal("management proxy failed", w.Body.String())
	}
	if w := request("POST", "/admin/media-service/agent/schemas", "{}", "Bearer admin"); w.Code != 404 || calls != 1 {
		t.Fatal("unlisted method proxied")
	}
	if w := request("GET", "/admin/media-service/agent/tasks/secret", "", "Bearer admin"); w.Code != 404 || calls != 1 {
		t.Fatal("unlisted path proxied")
	}
	if w := request("PUT", "/admin/media-service/bindings/0", `{"schema_id":"one","estimate_kind":"image"}`, "Bearer admin"); w.Code != 400 {
		t.Fatal("invalid group accepted")
	}
	if w := request("PUT", "/admin/media-service/bindings/1", `{"schema_id":"one","estimate_kind":"image","enabled":false}`, "Bearer admin"); w.Code != 200 {
		t.Fatal("binding save failed", w.Body.String())
	}
	if w := request("PUT", "/admin/media-service/agent/callback", `{"callback_secret":"not-from-browser"}`, "Bearer admin"); w.Code != 400 {
		t.Fatal("independent callback key accepted")
	}
}
