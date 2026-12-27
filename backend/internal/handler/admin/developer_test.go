package admin

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestDeveloperRoleGrants(t *testing.T) {
	router, _ := setupRoleStepUpRouter(t)
	payload := gin.H{"email": "dev@example.test", "password": "pass123", "role": "developer"}
	require.Equal(t, 401, doJSON(t, router, "POST", "/api/v1/admin/users", payload).Code)
	require.Equal(t, 401, doJSON(t, router, "PUT", "/api/v1/admin/users/1", payload).Code)
	svc := newStubAdminService()
	svc.users = append(svc.users, service.User{ID: 2, Role: service.RoleAdmin})
	h := NewUserHandler(svc, nil, nil, nil, nil, nil, nil)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyUserRole), service.RoleDeveloper) })
	r.POST("/users", h.Create)
	r.PUT("/users/:id", h.Update)
	for _, role := range []string{"admin", "developer"} {
		payload["role"] = role
		require.Equal(t, 403, doJSON(t, r, "POST", "/users", payload).Code)
		require.Equal(t, 403, doJSON(t, r, "PUT", "/users/1", payload).Code)
	}
	require.Equal(t, 403, doJSON(t, r, "PUT", "/users/2", gin.H{"password": "new-pass"}).Code)
	require.Equal(t, 200, doJSON(t, r, "PUT", "/users/1", gin.H{"role": "user", "notes": "test"}).Code)
}

func TestDeveloperUsageCosts(t *testing.T) {
	cost := 3.25
	logs := []service.UsageLog{{Account: &service.Account{ID: 42, Name: "demo"}, AccountStatsCost: &cost, AccountRateMultiplier: &cost, ActualCost: 2.5, TotalCost: 8}}
	stats := &usagestats.UsageStats{TotalAccountCost: &cost, TotalActualCost: 2.5, Endpoints: []usagestats.EndpointStat{{AccountCost: cost}}}
	for _, role := range []string{service.RoleDeveloper, service.RoleAdmin} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/api/v1/admin/usage", nil)
		c.Set(string(middleware.ContextKeyUserRole), role)
		raw, err := json.Marshal(adminUsageLogResponses(c, logs))
		require.NoError(t, err)
		require.Contains(t, string(raw), `"actual_cost":2.5`)
		require.Contains(t, string(raw), `"total_cost":8`)
		usageSummarySuccess(c, gin.H{"stats": stats, "today_account_cost": cost, "models": []usagestats.ModelStat{{AccountCost: cost}}, "id": int64(9007199254740993)})
		require.Contains(t, w.Body.String(), `"total_actual_cost":2.5`)
		require.Contains(t, w.Body.String(), "9007199254740993")
		require.Contains(t, string(raw), `"name":"demo"`)
		for _, key := range []string{"upstream_rate_multiplier", "account_rate_multiplier", "account_stats_cost", "total_account_cost", "today_account_cost", "account_cost"} {
			content := string(raw) + w.Body.String()
			if role == service.RoleDeveloper {
				require.NotContains(t, content, `"`+key+`"`)
			} else {
				require.Contains(t, content, `"`+key+`"`)
			}
		}
	}
}

func TestDeveloperOptionsAndSettings(t *testing.T) {
	raw, err := json.Marshal(optionForAccount(&service.Account{ID: 42, Name: "example", Credentials: map[string]any{"key": "secret"}, Extra: map[string]any{"billing": "private"}}))
	require.NoError(t, err)
	require.Contains(t, string(raw), "example")
	require.NotContains(t, string(raw), "credentials")
	require.NotContains(t, string(raw), "extra")
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set(string(middleware.ContextKeyUserRole), service.RoleDeveloper)
	settingsSuccess(c, gin.H{"payment_enabled": true, "payment_min_amount": 3, "site_name": "site"})
	require.NotContains(t, w.Body.String(), "payment_")
	require.Contains(t, w.Body.String(), "site_name")

	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyUserRole), service.RoleDeveloper) })
	r.PUT("/settings", (&SettingHandler{}).UpdateSettings)
	for _, name := range []string{"payment_enabled", "PAYMENT_VISIBLE_METHOD_WXPAY_ENABLED"} {
		require.Equal(t, 403, doJSON(t, r, "PUT", "/settings", gin.H{name: false}).Code)
	}
}
