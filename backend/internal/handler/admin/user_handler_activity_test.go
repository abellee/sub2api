//go:build unit

package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestUserHandlerListIncludesActivityFieldsAndSortParams(t *testing.T) {
	gin.SetMode(gin.TestMode)

	lastLoginAt := time.Date(2026, 4, 20, 8, 0, 0, 0, time.UTC)
	lastActiveAt := lastLoginAt.Add(30 * time.Minute)
	lastUsedAt := lastLoginAt.Add(90 * time.Minute)

	adminSvc := newStubAdminService()
	adminSvc.users = []service.User{
		{
			ID:           7,
			Email:        "activity@example.com",
			Username:     "activity-user",
			Role:         service.RoleUser,
			Status:       service.StatusActive,
			LastActiveAt: &lastActiveAt,
			LastUsedAt:   &lastUsedAt,
			CreatedAt:    lastLoginAt.Add(-24 * time.Hour),
			UpdatedAt:    lastLoginAt,
		},
	}
	handler := NewUserHandler(adminSvc, nil, nil, nil, nil, nil, nil)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(
		http.MethodGet,
		"/api/v1/admin/users?sort_by=last_used_at&sort_order=asc&search=activity",
		nil,
	)

	handler.List(c)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, "last_used_at", adminSvc.lastListUsers.sortBy)
	require.Equal(t, "asc", adminSvc.lastListUsers.sortOrder)
	require.Equal(t, "activity", adminSvc.lastListUsers.filters.Search)

	var resp struct {
		Code int `json:"code"`
		Data struct {
			Items []struct {
				LastActiveAt *time.Time `json:"last_active_at"`
				LastUsedAt   *time.Time `json:"last_used_at"`
			} `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &resp))
	require.Equal(t, 0, resp.Code)
	require.Len(t, resp.Data.Items, 1)
	require.WithinDuration(t, lastActiveAt, *resp.Data.Items[0].LastActiveAt, time.Second)
	require.WithinDuration(t, lastUsedAt, *resp.Data.Items[0].LastUsedAt, time.Second)
}

func TestUserHandlerGetByIDIncludesActivityFields(t *testing.T) {
	gin.SetMode(gin.TestMode)

	lastLoginAt := time.Date(2026, 4, 20, 8, 0, 0, 0, time.UTC)
	lastActiveAt := lastLoginAt.Add(30 * time.Minute)
	lastUsedAt := lastLoginAt.Add(90 * time.Minute)

	adminSvc := newStubAdminService()
	adminSvc.users = []service.User{
		{
			ID:           8,
			Email:        "detail@example.com",
			Username:     "detail-user",
			Role:         service.RoleUser,
			Status:       service.StatusActive,
			LastActiveAt: &lastActiveAt,
			LastUsedAt:   &lastUsedAt,
			CreatedAt:    lastLoginAt.Add(-24 * time.Hour),
			UpdatedAt:    lastLoginAt,
		},
	}
	handler := NewUserHandler(adminSvc, nil, nil, nil, nil, nil, nil)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Params = gin.Params{{Key: "id", Value: "8"}}
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/users/8", nil)

	handler.GetByID(c)

	require.Equal(t, http.StatusOK, recorder.Code)

	var resp struct {
		Code int `json:"code"`
		Data struct {
			LastActiveAt *time.Time `json:"last_active_at"`
			LastUsedAt   *time.Time `json:"last_used_at"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &resp))
	require.Equal(t, 0, resp.Code)
	require.WithinDuration(t, lastActiveAt, *resp.Data.LastActiveAt, time.Second)
	require.WithinDuration(t, lastUsedAt, *resp.Data.LastUsedAt, time.Second)
}

type adaptiveUserListCache struct{ service.ConcurrencyCache }

func (adaptiveUserListCache) AdaptiveConcurrency() service.ConcurrencyRange {
	return service.ConcurrencyRange{Min: 50, Max: 600}
}

func (adaptiveUserListCache) GetUsersLoadBatch(_ context.Context, users []service.UserWithConcurrency) (map[int64]*service.UserLoadInfo, error) {
	return map[int64]*service.UserLoadInfo{users[0].ID: {CurrentConcurrency: 18, AdaptiveLimit: 68, AdaptiveWindowSeconds: 5}}, nil
}

func TestUserHandlerAdaptiveConcurrencyList(t *testing.T) {
	adminSvc := newStubAdminService()
	adminSvc.users = []service.User{{ID: 2, Concurrency: 3}}
	h := NewUserHandler(adminSvc, service.NewConcurrencyService(adaptiveUserListCache{}), nil, nil, nil, nil, nil)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/users", nil)
	h.List(c)
	require.Equal(t, http.StatusOK, rec.Code)
	var resp struct {
		Data struct{ Items []UserWithConcurrency }
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Len(t, resp.Data.Items, 1)
	row := resp.Data.Items[0]
	require.Equal(t, 18, row.CurrentConcurrency)
	require.Equal(t, 68, row.Concurrency)
	require.Equal(t, 5, row.AdaptiveWindowSeconds)
	require.Equal(t, &service.ConcurrencyRange{Min: 50, Max: 600}, row.AdaptiveConcurrency)
	require.Equal(t, 3, adminSvc.users[0].Concurrency)
}

func TestDeveloperUserDetailsAndEdits(t *testing.T) {
	svc := newStubAdminService()
	svc.users = []service.User{{ID: 2, Role: service.RoleUser, Email: "fixture@example.test", Balance: 15}}
	h := NewUserHandler(svc, nil, nil, nil, nil, nil, nil)
	engine := gin.New()
	engine.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyUserRole), service.RoleDeveloper) })
	engine.GET("/users/:id", h.GetByID)
	engine.PUT("/users/:id", h.Update)
	do := func(method, path, body string, status int) string {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		engine.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, body)
		return w.Body.String()
	}
	do("GET", "/users/2", "", 403)
	label := do("GET", "/users/2?include_deleted=true", "", 200)
	require.Contains(t, label, "fixture@example.test")
	require.NotContains(t, label, "balance")
	for _, body := range []string{
		`{"balance":0}`, `{"allowed_groups":[]}`, `{"original_allowed_groups":[]}`,
		`{"restrict_public_groups":false}`, `{"group_rates":{"2":null}}`, `{"chat_group_user_id":""}`,
		`{"chat_group_joined_at":null}`, `{"chat_group_left_at":null}`, `{"chat_group_bound_at":null}`,
	} {
		do("PUT", "/users/2", body, 403)
	}
	do("PUT", "/users/2", `{"notes":"ok","status":"disabled","concurrency":2}`, 200)
}
