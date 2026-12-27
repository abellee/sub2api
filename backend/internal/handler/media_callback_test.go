package handler

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/mediahub"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestMediaCallbackPostgresSettings(t *testing.T) {
	port := os.Getenv("MEDIA_CALLBACK_TEST_PG_PORT")
	if port == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	db, err := sql.Open("postgres", "postgres://postgres@127.0.0.1:"+port+"/callback_test?sslmode=disable&connect_timeout=3")
	require.NoError(t, err)
	defer db.Close()
	ddl, err := migrations.FS.ReadFile("316_media_callbacks.sql")
	require.NoError(t, err)
	_, err = db.Exec("CREATE TABLE users(id BIGINT PRIMARY KEY); INSERT INTO users(id) VALUES(2);" + string(ddl))
	require.NoError(t, err)
	cfg := &config.Config{}
	cfg.Totp.EncryptionKey = strings.Repeat("ab", 32)
	enc, err := repository.NewAESEncryptor(cfg)
	require.NoError(t, err)
	cb := service.NewMediaCallbacks(db, enc)
	h := &MediaHubController{links: mediahub.NewResultLinkStore(db), callbacks: cb}
	router := gin.New()
	h.RegisterUser(router.Group("", func(c *gin.Context) { c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2}) }))
	call := func(method, path, body string, code int) string {
		req := httptest.NewRequest(method, "/media-files/callback"+path, strings.NewReader(body))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, code, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "test-signing-secret")
		return w.Body.String()
	}
	before := time.Now().Add(-time.Minute)
	call("PUT", "", `{"url":"https://127.0.0.1/hook","secret":"test-signing-secret"}`, 400)
	call("PUT", "", `{"url":"https://203.0.113.2/hook","secret":"test-signing-secret"}`, 200)
	call("POST", "/test", `{"url":"https://203.0.113.2/changed"}`, 400)
	call("PUT", "", `{"url":"https://203.0.113.2/hook"}`, 200)
	require.Contains(t, call("GET", "", "", 200), "203.0.113.2")
	var encrypted string
	require.NoError(t, db.QueryRow("SELECT ciphertext FROM media_callbacks WHERE user_id=2").Scan(&encrypted))
	require.NotContains(t, encrypted, "203.0.113.2")
	require.NotContains(t, encrypted, "test-signing-secret")
	old, err := cb.Load(context.Background(), 2, before)
	require.NoError(t, err)
	require.Empty(t, old.URL)
	saved, err := cb.Load(context.Background(), 2, time.Time{})
	require.NoError(t, err)
	require.Equal(t, "test-signing-secret", saved.Secret)
	call("DELETE", "", "", 200)
	require.NotContains(t, call("GET", "", "", 200), "203.0.113.2")
}

func TestMediaCallbackPayload(t *testing.T) {
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Media-Error-Status", "200")
		fmt.Fprint(w, `{"error":{"message":"未通过内容安全审核 private https://provider.invalid/token"}}`)
	}))
	defer remote.Close()
	h := &MediaHubRelayHandler{client: remote.Client(), cfg: MediaHubConfig{MediadBaseURL: remote.URL, RelaySecret: "internal"}}
	ctx := context.Background()
	n := mediahub.TaskNotification{UserID: 2, KeyID: 2, TaskID: "mtask_2", URLs: []string{"https://files.example/downloads/mtask_2/f0001.mp4?token=signed"}, State: []byte(`{"status":"failed","error_message":"private diagnostic"}`)}
	for stage, status := range map[string]string{"accepted": "processing", "submit_unknown": "submitting", "succeeded": "succeeded", "failed": "failed"} {
		n.Status = stage
		body, err := h.notificationBody(ctx, n)
		require.NoError(t, err)
		require.Equal(t, n.TaskID, body["task_id"])
		require.Equal(t, "task."+stage, body["event"])
		require.Equal(t, status, body["status"])
		require.Equal(t, n.TaskID+"."+stage, body["event_id"])
		if stage == "succeeded" {
			require.Equal(t, n.URLs[0], body["url"])
			require.Equal(t, n.URLs, body["urls"])
		} else {
			require.NotContains(t, body, "url")
			require.NotContains(t, body, "urls")
		}
		if stage == "failed" {
			require.Equal(t, mediaSafetyMessage, body["error"].(gin.H)["message"])
		} else {
			require.NotContains(t, body, "error")
		}
	}
	n.Status = "succeeded"
	n.URLs = []string{"https://provider.invalid/video"}
	_, err := h.notificationBody(ctx, n)
	require.Error(t, err)
}

func TestMediaCallbackSignedStages(t *testing.T) {
	count := 0
	const secret = "internal"
	server := mediahub.NewSettleServer(func() string { return secret }, mediaResultSinkFunc(func(mediahub.SettleRequest) error { t.Fatal("unexpected settlement"); return nil }), time.Hour)
	server.Notify = func(ctx context.Context, n mediahub.TaskNotification) error {
		count++
		if count == 1 {
			return fmt.Errorf("retry")
		}
		require.EqualValues(t, 2, n.UserID)
		return nil
	}
	send := func(stage, key string, want int) {
		raw, _ := json.Marshal(gin.H{"event": "task.notification", "user_id": "2", "task_id": "mtask_2", "received_at": time.Now(), "status": stage})
		r := httptest.NewRequest("POST", "/internal/media/settle", bytes.NewReader(raw))
		stamp := strconv.FormatInt(time.Now().Unix(), 10)
		r.Header.Set(mediahub.HeaderTimestamp, stamp)
		r.Header.Set(mediahub.HeaderSignature, mediahub.Sign(key, stamp, r.Method, r.URL.Path, raw))
		w := httptest.NewRecorder()
		server.ServeHTTP(w, r)
		require.Equal(t, want, w.Code)
	}
	send("accepted", "incorrect", 401)
	send("accepted", secret, 503)
	send("accepted", secret, 204)
	send("accepted", secret, 204)
	send("succeeded", secret, 204)
	require.Equal(t, 3, count)
}
