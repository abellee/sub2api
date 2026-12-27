package routes

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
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
	dir := t.TempDir()
	t.Setenv("MEDIAHUB_CONFIG_PATH", filepath.Join(dir, "settings.json"))
	t.Setenv("MEDIAHUB_STORE_PATH", filepath.Join(dir, "bindings.json"))
	h := &handler.Handlers{MediaLinks: mediahub.NewResultLinkStore(db), MediaCallbacks: cb}
	require.NoError(t, handler.InitMediaHub(h))
	router := gin.New()
	h.MediaHub.RegisterUser(router.Group("", func(c *gin.Context) { c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2}) }))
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
