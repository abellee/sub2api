package handler

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

type setupTestUser struct{ version int64 }

func (u *setupTestUser) GetByID(_ context.Context, id int64) (*service.User, error) {
	if id != 2 {
		return nil, service.ErrUserNotFound
	}
	return &service.User{ID: 2, Status: service.StatusActive, TokenVersion: u.version}, nil
}

type setupTestKeys struct{ created *service.APIKey }

func (k *setupTestKeys) GetAvailableGroups(context.Context, int64) ([]service.Group, error) {
	return []service.Group{{ID: 9, Name: "Example", Platform: "openai"}, {ID: 10, GroupType: "image"}}, nil
}
func (k *setupTestKeys) GetByID(_ context.Context, id int64) (*service.APIKey, error) {
	if k.created == nil || id != k.created.ID {
		return nil, service.ErrAPIKeyNotFound
	}
	return k.created, nil
}
func (k *setupTestKeys) Create(_ context.Context, owner int64, request service.CreateAPIKeyRequest) (*service.APIKey, error) {
	k.created = &service.APIKey{ID: 3, UserID: owner, GroupID: request.GroupID, Key: "fixture-only", Status: service.StatusActive}
	return k.created, nil
}
func TestDesktopSetup(t *testing.T) {
	db := miniredis.RunT(t)
	store := redis.NewClient(&redis.Options{Addr: db.Addr()})
	defer store.Close()
	users := &setupTestUser{}
	h := DesktopSetup{store, users, &setupTestKeys{}}
	router := gin.New()
	router.POST("/start", h.Start)
	router.POST("/consent", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
	}, h.Consent)
	router.POST("/token", h.Token)
	router.Use(h.Authenticate)
	router.GET("/groups", h.Groups)
	router.GET("/keys/:id/status", h.KeyStatus)
	router.POST("/keys", h.CreateKey)
	router.POST("/revoke", h.Revoke)
	var token string
	call := func(method, path string, body any, want int) map[string]any {
		t.Helper()
		data, err := json.Marshal(body)
		require.NoError(t, err)
		mime := "application/json"
		if form, ok := body.(url.Values); ok {
			data = []byte(form.Encode())
			mime = "application/x-www-form-urlencoded"
		}
		req := httptest.NewRequest(method, path, strings.NewReader(string(data)))
		req.Header.Set("Content-Type", mime)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, want, w.Code, w.Body.String())
		if want != 200 {
			return nil
		}
		var out map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
		if data, ok := out["data"].(map[string]any); ok {
			return data
		}
		return out
	}
	verifier := setupDigest("test-verifier")
	redirect := "http://127.0.0.1:50321/callback"
	start := setupRequest{Client: setupClient, ResponseType: "code", Scope: setupScope, Redirect: redirect, State: setupDigest("state"), Challenge: setupDigest(verifier), Method: "S256"}
	invalid := start
	invalid.Redirect = "https://example.com/callback"
	call("POST", "/start", invalid, 400)
	invalid = start
	invalid.Scope = "admin"
	call("POST", "/start", invalid, 400)
	call("GET", "/groups", nil, 401)
	expired := call("POST", "/start", start, 200)
	db.FastForward(6 * time.Minute)
	call("POST", "/consent", expired, 400)
	authorize := func(allow bool) url.Values {
		t.Helper()
		id := call("POST", "/start", start, 200)
		require.Equal(t, id, call("POST", "/consent", id, 200))
		id["approved"] = allow
		out := call("POST", "/consent", id, 200)
		call("POST", "/consent", id, 400)
		target, err := url.Parse(out["redirect_url"].(string))
		require.NoError(t, err)
		require.Equal(t, start.State, target.Query().Get("state"))
		if !allow {
			require.Equal(t, "access_denied", target.Query().Get("error"))
			require.Empty(t, target.Query().Get("code"))
			return nil
		}
		return url.Values{"client_id": {setupClient}, "code": {target.Query().Get("code")}, "code_verifier": {verifier}, "redirect_uri": {redirect}, "grant_type": {"authorization_code"}}
	}
	authorize(false)
	form := authorize(true)
	form.Set("code_verifier", setupDigest("different"))
	call("POST", "/token", form, 400)
	form.Set("code_verifier", verifier)
	form.Set("redirect_uri", "http://127.0.0.1:56789/callback")
	call("POST", "/token", form, 400)
	form.Set("redirect_uri", redirect)
	reply := call("POST", "/token", form, 200)
	require.Equal(t, "setup:groups", reply["scope"])
	require.NotContains(t, reply, "refresh_token")
	call("POST", "/token", form, 400)
	token = reply["access_token"].(string)
	groups := call("GET", "/groups", nil, 200)
	require.Equal(t, float64(2), groups["owner"])
	require.Len(t, groups["groups"], 1)
	call("POST", "/keys", gin.H{"group_id": 10}, 403)
	created := call("POST", "/keys", gin.H{"group_id": 9}, 200)
	require.Equal(t, "fixture-only", created["key"])
	status := call("GET", "/keys/3/status", nil, 200)
	require.True(t, status["active"].(bool))
	require.NotContains(t, status, "key")
	call("POST", "/revoke", nil, 204)
	call("GET", "/groups", nil, 401)
	token = call("POST", "/token", authorize(true), 200)["access_token"].(string)
	users.version++
	call("GET", "/groups", nil, 401)
	token = call("POST", "/token", authorize(true), 200)["access_token"].(string)
	db.FastForward(16 * time.Minute)
	call("GET", "/groups", nil, 401)
}
