package routes

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	_ "modernc.org/sqlite"
)

type monitorGroups struct{ service.AdminService }

func (monitorGroups) GetAllGroupsIncludingInactive(context.Context) ([]service.Group, error) {
	return []service.Group{{ID: 82, Name: "Desktop", RateMultiplier: 2}}, nil
}

type monitorUsage struct{ service.UsageLogRepository }

func (monitorUsage) GetDashboardStats(context.Context) (*usagestats.DashboardStats, error) {
	return &usagestats.DashboardStats{
		TotalUsers: 328, TodayNewUsers: 11, ActiveUsers: 79, Rpm: 122, Tpm: 345678,
		TotalAPIKeys: 900, TotalAccounts: 34, TotalActualCost: 100,
	}, nil
}

func (monitorUsage) GetUsageTrendWithUsageFilters(_ context.Context, start, end time.Time, granularity string, filters usagestats.UsageLogFilters) ([]usagestats.TrendDataPoint, error) {
	return []usagestats.TrendDataPoint{{Date: start.UTC().Format(time.RFC3339), Requests: filters.GroupID}}, nil
}
func (monitorUsage) GetGroupStatsWithUsageFilters(_ context.Context, start, end time.Time, filters usagestats.UsageLogFilters) ([]usagestats.GroupStat, error) {
	return []usagestats.GroupStat{{GroupID: filters.GroupID, AccountCost: 3.5}}, nil
}
func (monitorUsage) GetStatsWithFilters(_ context.Context, f usagestats.UsageLogFilters) (*usagestats.UsageStats, error) {
	if f.AccountID != 0 || f.UserID != 0 || f.APIKeyID != 0 || f.Model != "" {
		return nil, fmt.Errorf("unexpected personal filter")
	}
	return &usagestats.UsageStats{TotalRequests: f.GroupID, TotalTokens: int64(f.EndTime.Sub(*f.StartTime).Hours()), TotalActualCost: 4.5}, nil
}

type monitorUsers struct{ service.UserRepository }

func (monitorUsers) MonitorUserIdentities(context.Context, []int64) ([]service.User, error) {
	return []service.User{
		{ID: 31, Email: "alice@example.org", Notes: "  "},
		{ID: 42, Email: "private@example.org", Notes: "  测试团队  "},
		{ID: 20, Email: "a@site.example"},
	}, nil
}

type monitorCounts struct{ service.ConcurrencyCache }

func (monitorCounts) MonitorUserCounts(context.Context) (map[int64]int, error) {
	return map[int64]int{31: 1, 42: 9, 20: 1}, nil
}

type monitorOps struct{ service.OpsRepository }

func (monitorOps) GetDashboardOverview(_ context.Context, f *service.OpsDashboardFilter) (*service.OpsDashboardOverview, error) {
	return &service.OpsDashboardOverview{StartTime: f.StartTime, EndTime: f.EndTime, GroupID: f.GroupID, SuccessCount: 15}, nil
}
func (monitorOps) GetLatestSystemMetrics(context.Context, int) (*service.OpsSystemMetricsSnapshot, error) {
	return nil, sql.ErrNoRows
}
func (monitorOps) ListJobHeartbeats(context.Context) ([]*service.OpsJobHeartbeat, error) {
	return nil, nil
}

func monitorFixture(t *testing.T, management, creative, monitor bool) *mcpOAuthHTTPFixture {
	t.Helper()
	return newMCPOAuthHTTPFixture(t, service.RoleAdmin, func(h *handler.Handlers, cfg *config.Config, values map[string]string) {
		cfg.MCP.ManagementDisabled = !management
		values[service.SettingKeyMonitorOAuthEnabled] = strconv.FormatBool(monitor)
		values["admin_compliance_acknowledgement:7"] = `{"version":"` + service.AdminComplianceVersion + `"}`
		h.Admin.Group = admin.NewGroupHandler(monitorGroups{}, nil, nil)
		h.Admin.Dashboard = admin.NewDashboardHandler(service.NewDashboardService(monitorUsage{}, nil, nil, nil), nil)
		h.Admin.Usage = admin.NewUsageHandler(service.NewUsageService(monitorUsage{}, nil, nil, nil), nil, nil, nil)
		h.Admin.Ops = admin.NewOpsHandler(service.NewOpsService(monitorOps{}, nil, nil, nil, monitorUsers{}, service.NewConcurrencyService(monitorCounts{}), nil, nil, nil, nil, nil))
		if !creative {
			return
		}
		dir := t.TempDir()
		t.Setenv("MEDIAHUB_CONFIG_PATH", filepath.Join(dir, "config.json"))
		t.Setenv("MEDIAHUB_STORE_PATH", filepath.Join(dir, "bindings.json"))
		t.Setenv("MEDIAHUB_MEDIAD_BASE_URL", "http://127.0.0.1:9999")
		for _, key := range []string{"MEDIAHUB_RELAY_SECRET", "MEDIAHUB_CALLBACK_SECRET", "CREATIVE_MCP_SECRET"} {
			t.Setenv(key, strings.Repeat("t", 32))
		}
		db, err := sql.Open("sqlite", ":memory:")
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })
		db.SetMaxOpenConns(1)
		_, err = db.Exec(`CREATE TABLE creative_mcp_config(config text,version int,singleton int);
            INSERT INTO creative_mcp_config VALUES('{"enabled":true}',1,1)`)
		require.NoError(t, err)
		h.CreativeDB = db
		h.OpenAIGateway = &handler.OpenAIGatewayHandler{}
		require.NoError(t, handler.InitMediaHub(h))
	})
}

func TestMCPOAuthIndependentSwitches(t *testing.T) {
	for mask := 0; mask < 8; mask++ {
		management, creative, monitor := mask&1 != 0, mask&2 != 0, mask&4 != 0
		t.Run(fmt.Sprintf("management=%t/creative=%t/monitor=%t", management, creative, monitor), func(t *testing.T) {
			f := monitorFixture(t, management, creative, monitor)
			get := func(path string) mcpOAuthHTTPResult { return f.request(t, "GET", path, "", "", nil, true) }
			metadata := get("/.well-known/oauth-authorization-server")
			for path, enabled := range map[string]bool{"/api/v1/mcp": management, "/api/v1/mcp/media": creative, service.MonitorResourcePath: monitor} {
				res := get("/.well-known/oauth-protected-resource" + path)
				if !enabled {
					require.Equal(t, 404, res.status, path)
					continue
				}
				require.Equal(t, 200, res.status, path)
				require.Equal(t, f.server.URL+path, gjson.GetBytes(res.body, "resource").String())
				require.Equal(t, service.OAuthScopeForResource(path), gjson.GetBytes(res.body, "scopes_supported.0").String())
			}
			if mask == 0 {
				require.Equal(t, 503, metadata.status)
				require.Equal(t, 503, f.json(t, "POST", "/api/v1/mcp/oauth/register", "", nil).status)
				return
			}
			require.Equal(t, 200, metadata.status, string(metadata.body))
			require.NotContains(t, string(metadata.body), "attacker")
			scopes := gjson.GetBytes(metadata.body, "scopes_supported").String()
			require.Equal(t, management || creative, strings.Contains(scopes, `"mcp"`))
			require.Equal(t, monitor, strings.Contains(scopes, `"monitor:read"`))
			if management {
				_, tokens := f.authorize(t, service.MCPScopeAdmin, true)
				require.Equal(t, "mcp", tokens.Scope)
			}
			if creative {
				f.resource = f.cfg.MCP.PublicURL + "/media"
				_, tokens := f.authorize(t, service.MCPScopeUser, false)
				require.Equal(t, "mcp", tokens.Scope)
				if monitor {
					require.Equal(t, 401, f.request(t, "GET", "/api/v1/monitor/groups/all", tokens.AccessToken, "", nil, false).status)
				}
			}
			if monitor {
				f.resource = f.server.URL + service.MonitorResourcePath
				client, tokens := f.authorize(t, service.MCPScopeAdmin, true)
				require.Equal(t, "monitor:read", tokens.Scope)
				refresh := f.form(t, "/api/v1/mcp/oauth/token", url.Values{"grant_type": {"refresh_token"}, "client_id": {client.ClientID}, "refresh_token": {tokens.RefreshToken}})
				require.Equal(t, 200, refresh.status, string(refresh.body))
				rotated := gjson.GetBytes(refresh.body, "access_token").String()
				require.Equal(t, "monitor:read", gjson.GetBytes(refresh.body, "scope").String())
				res := f.request(t, "GET", "/api/v1/monitor/groups/all", rotated, "", nil, false)
				require.Equal(t, 200, res.status, string(res.body))
				require.JSONEq(t, `[{"id":82,"name":"Desktop"}]`, gjson.GetBytes(res.body, "data").Raw)
			}
		})
	}
}

func TestMCPOAuthDesktopReadsAndIsolation(t *testing.T) {
	f := monitorFixture(t, false, true, true)
	f.resource = f.server.URL + service.MonitorResourcePath
	client, tokens := f.authorize(t, service.MCPScopeAdmin, true)
	get := func(path string) mcpOAuthHTTPResult {
		return f.request(t, http.MethodGet, service.MonitorResourcePath+path, tokens.AccessToken, "", nil, false)
	}
	for _, credential := range []string{"browser-session", "sk-inference-key", tokens.RefreshToken, ""} {
		res := f.request(t, "GET", "/api/v1/monitor/groups/all", credential, "", nil, false)
		require.Equal(t, 401, res.status)
		require.Contains(t, res.header.Get("WWW-Authenticate"), `scope="monitor:read"`)
	}
	require.Equal(t, 503, f.rpc(t, tokens.AccessToken, "tools/list", map[string]any{}).status)
	req := httptest.NewRequest("POST", "/api/v1/internal/creative/list", nil)
	req.Header.Set("X-Creative-Service", strings.Repeat("t", 32))
	req.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	require.Equal(t, 401, rec.Code)
	auth := service.NewAuthService(nil, nil, nil, nil, f.cfg, f.settings, nil, nil, nil, nil, nil, nil, nil)
	rest := gin.New()
	rest.GET("/api/v1/admin/groups/all", gin.HandlerFunc(middleware.NewAdminAuthMiddleware(auth, nil, f.settings, nil)), f.handlers.Admin.Group.GetAll)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/v1/admin/groups/all", nil)
	req.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
	rest.ServeHTTP(rec, req)
	require.Equal(t, 401, rec.Code)
	require.Equal(t, 404, get("/users").status)
	live := get("/ops/user-concurrency?user_id=42&group_id=7")
	require.Equal(t, 200, live.status, string(live.body))
	require.JSONEq(t, `{"enabled":true,"users":[
		{"user_id":42,"display_name":"测试团队","current_in_use":9},
		{"user_id":20,"display_name":"a***@site.example","current_in_use":1},
		{"user_id":31,"display_name":"a***e@example.org","current_in_use":1}
	]}`, gjson.GetBytes(live.body, "data").Raw)
	require.Equal(t, "no-store", live.header.Get("Cache-Control"))
	require.Equal(t, 404, f.json(t, "POST", "/api/v1/monitor/groups/all", tokens.AccessToken, nil).status)
	groups := get("/groups/all")
	require.Equal(t, 200, groups.status)
	require.JSONEq(t, `[{"id":82,"name":"Desktop"}]`, gjson.GetBytes(groups.body, "data").Raw)
	query := "?group_id=82&start_date=2026-02-10&end_date=2026-02-11&timezone=Asia%2FShanghai&granularity=hour&user_id=7&account_id=3&api_key_id=5&include_users_trend=true&nocache=true"
	snapshot := get("/dashboard/snapshot-v2" + query)
	require.Equal(t, 200, snapshot.status, string(snapshot.body))
	data := gjson.GetBytes(snapshot.body, "data")
	require.Equal(t, "hour", data.Get("granularity").String())
	require.Equal(t, "2026-02-09T16:00:00Z", data.Get("trend.0.date").String())
	require.Equal(t, 3.5, data.Get("groups.0.account_cost").Float())
	require.False(t, data.Get("users_trend").Exists())
	require.False(t, data.Get("site_stats").Exists())
	summary := get("/dashboard/snapshot-v2" + query + "&include_site_stats=1&include_stats=true")
	require.Equal(t, 200, summary.status, string(summary.body))
	aggregate := gjson.GetBytes(summary.body, "data")
	require.JSONEq(t, `{"total_users":328,"today_new_users":11,"active_users":79,"rpm":122,"tpm":345678}`, aggregate.Get("site_stats").Raw)
	require.False(t, aggregate.Get("stats").Exists())
	require.False(t, aggregate.Get("users_trend").Exists())
	require.Equal(t, "hit", strings.ToLower(get("/dashboard/snapshot-v2"+query).header.Get("X-Snapshot-Cache")))
	stats := get("/usage/stats" + query)
	require.Equal(t, 200, stats.status, string(stats.body))
	require.Equal(t, int64(82), gjson.GetBytes(stats.body, "data.total_requests").Int())
	require.Equal(t, int64(48), gjson.GetBytes(stats.body, "data.total_tokens").Int())
	require.Equal(t, "hit", strings.ToLower(get("/usage/stats"+query).header.Get("X-Usage-Stats-Cache")))
	ops := get("/ops/dashboard/overview?group_id=82&start_time=2026-02-10T00:00:00Z&end_time=2026-02-10T12:00:00Z&mode=raw")
	require.Equal(t, 200, ops.status, string(ops.body))
	require.Equal(t, int64(82), gjson.GetBytes(ops.body, "data.group_id").Int())
	require.Equal(t, int64(15), gjson.GetBytes(ops.body, "data.success_count").Int())
	require.Equal(t, "2026-02-10T12:00:00Z", gjson.GetBytes(ops.body, "data.end_time").String())
	grants := f.request(t, "GET", "/api/v1/user/mcp/grants", "browser-session", "", nil, false)
	grant := gjson.GetBytes(grants.body, "data.0")
	require.True(t, grant.Get("monitor").Bool())
	require.True(t, grant.Get("read_only").Bool())
	require.Equal(t, 200, f.request(t, "DELETE", "/api/v1/user/mcp/grants/"+grant.Get("id").String(), "browser-session", "", nil, false).status)
	require.Equal(t, 401, get("/groups/all").status)
	refresh := f.form(t, "/api/v1/mcp/oauth/token", url.Values{"grant_type": {"refresh_token"}, "client_id": {client.ClientID}, "refresh_token": {tokens.RefreshToken}, "resource": {f.resource}})
	require.Equal(t, 400, refresh.status)
}

func TestMCPOAuthDesktopLivePermissions(t *testing.T) {
	for _, change := range []string{"switch", "role", "status"} {
		t.Run(change, func(t *testing.T) {
			f := monitorFixture(t, false, true, true)
			f.resource = f.server.URL + service.MonitorResourcePath
			client, tokens := f.authorize(t, service.MCPScopeAdmin, true)
			read := func() int {
				return f.request(t, "GET", "/api/v1/monitor/groups/all", tokens.AccessToken, "", nil, false).status
			}
			require.Equal(t, 200, read())
			refresh := func(resource, scope string) mcpOAuthHTTPResult {
				return f.form(t, "/api/v1/mcp/oauth/token", url.Values{"grant_type": {"refresh_token"}, "client_id": {client.ClientID}, "refresh_token": {tokens.RefreshToken}, "resource": {resource}, "scope": {scope}})
			}
			require.Equal(t, 400, refresh(f.cfg.MCP.PublicURL+"/media", "").status)
			require.Equal(t, 400, refresh(f.resource, "mcp").status)
			input := mcpOAuthRouteAuthorization(client.ClientID, f.resource)
			input.Scope = service.MonitorOAuthScope
			readOnly := true
			consent := service.MCPOAuthConsentInput{Authorization: input, Approved: true, Scope: service.MCPScopeAdmin, ReadOnly: &readOnly}
			switch change {
			case "switch":
				pending := f.json(t, "POST", "/api/v1/user/mcp/authorize", "browser-session", consent)
				require.Equal(t, 200, pending.status, string(pending.body))
				redirect, err := url.Parse(gjson.GetBytes(pending.body, "data.redirect_url").String())
				require.NoError(t, err)
				require.NotEmpty(t, redirect.Query().Get("code"))
				// Save from another instance while this server's enabled decision is still cached.
				require.NoError(t, f.peer.UpdateSettings(t.Context(), &service.SystemSettings{MonitorOAuthEnabled: false}))
				require.Equal(t, 503, read())
				exchange := f.form(t, "/api/v1/mcp/oauth/token", url.Values{"grant_type": {"authorization_code"}, "client_id": {client.ClientID}, "code": {redirect.Query().Get("code")}, "redirect_uri": {input.RedirectURI}, "code_verifier": {mcpOAuthRouteVerifier}, "resource": {f.resource}})
				require.Equal(t, 503, exchange.status)
				grants := f.request(t, "GET", "/api/v1/user/mcp/grants", "browser-session", "", nil, false)
				require.True(t, gjson.GetBytes(grants.body, "data.0.invalidated").Bool())
				require.Equal(t, 404, f.request(t, "GET", "/.well-known/oauth-protected-resource/api/v1/monitor", "", "", nil, false).status)
				discovery := f.request(t, "GET", "/.well-known/oauth-authorization-server", "", "", nil, false)
				require.Equal(t, 200, discovery.status)
				require.NotContains(t, string(discovery.body), "monitor:read")
				f.resource = f.cfg.MCP.PublicURL + "/media"
				_, creative := f.authorize(t, service.MCPScopeUser, false)
				require.Equal(t, "mcp", creative.Scope)
			case "role":
				f.users.user.Role = service.RoleUser
				require.Equal(t, 401, read())
			case "status":
				f.users.user.Status = service.StatusDisabled
				require.Equal(t, 401, read())
			}
			require.NotEqual(t, 200, f.json(t, "POST", "/api/v1/user/mcp/authorize", "browser-session", consent).status)
			require.Equal(t, 400, refresh("", "").status)
			require.Equal(t, 400, refresh(input.Resource, service.MonitorOAuthScope).status)
			revoked := f.form(t, "/api/v1/mcp/oauth/revoke", url.Values{"client_id": {client.ClientID}, "token": {tokens.RefreshToken}})
			require.Equal(t, 200, revoked.status)
		})
	}
}

func TestMCPOAuthDesktopRateLimit(t *testing.T) {
	f := newMCPOAuthHTTPFixture(t, service.RoleAdmin, func(h *handler.Handlers, cfg *config.Config, values map[string]string) {
		values[service.SettingKeyMonitorOAuthEnabled] = "true"
		values["admin_compliance_acknowledgement:7"] = `{"version":"` + service.AdminComplianceVersion + `"}`
		values[service.SettingKeyPanelRateLimitSettings] = `{"enabled":true,"user_rpm":10,"heavy_rpm":1,"exempt_admin":false}`
		h.Admin.Usage = admin.NewUsageHandler(service.NewUsageService(monitorUsage{}, nil, nil, nil), nil, nil, nil)
	})
	f.resource = f.server.URL + service.MonitorResourcePath
	_, tokens := f.authorize(t, service.MCPScopeAdmin, true)
	for _, status := range []int{200, 429} {
		res := f.request(t, "GET", "/api/v1/monitor/usage/stats", tokens.AccessToken, "", nil, false)
		require.Equal(t, status, res.status, string(res.body))
	}
}
