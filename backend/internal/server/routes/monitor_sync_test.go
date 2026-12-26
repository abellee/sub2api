package routes

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestMCPOAuthDesktopEncryptedSync(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	schema, err := os.ReadFile("../../../migrations/313_monitor_configs.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(schema))
	require.NoError(t, err)
	teamSchema, err := os.ReadFile("../../../migrations/314_monitor_team_upstreams.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(teamSchema))
	require.NoError(t, err)
	var store *service.MonitorConfigStore
	f := newMCPOAuthHTTPFixture(t, service.RoleAdmin, func(h *handler.Handlers, cfg *config.Config, values map[string]string) {
		values[service.SettingKeyMonitorOAuthEnabled] = "true"
		values["admin_compliance_acknowledgement:7"] = `{"version":"` + service.AdminComplianceVersion + `"}`
		cfg.Totp.EncryptionKeyConfigured = true
		cfg.Totp.EncryptionKey = strings.Repeat("19", 32)
		enc, err := repository.NewAESEncryptor(cfg)
		require.NoError(t, err)
		store = service.NewMonitorConfigStore(db, enc)
		h.MCPOAuth.SetMonitorConfigStore(store)
		h.Admin.Group = admin.NewGroupHandler(monitorGroups{}, nil, nil)
	})
	const path = service.MonitorSyncPath + "/config/servers"
	const teamPath = service.MonitorSyncPath + "/config/team"
	f.resource = f.server.URL + service.MonitorResourcePath
	_, old := f.authorize(t, service.MCPScopeAdmin, true)
	for _, method := range []string{"GET", "PUT"} {
		require.Equal(t, 401, f.json(t, method, path, old.AccessToken, nil).status)
		require.Equal(t, 401, f.json(t, method, teamPath, old.AccessToken, nil).status)
	}
	f.resource += "/sync"
	meta := f.request(t, "GET", "/.well-known/oauth-authorization-server", "", "", nil, false)
	require.Contains(t, string(meta.body), service.MonitorSyncScope)
	client, token := f.authorize(t, service.MCPScopeAdmin, false)
	require.Equal(t, service.MonitorSyncScope, token.Scope)
	get := func(path string) mcpOAuthHTTPResult {
		return f.request(t, "GET", path, token.AccessToken, "", nil, false)
	}
	require.Equal(t, 200, get(service.MonitorSyncPath+"/groups/all").status)
	require.Equal(t, 401, get(service.MonitorResourcePath+"/groups/all").status)
	require.Equal(t, 400, get(service.MonitorSyncPath+"/config/unknown").status)
	require.True(t, gjson.GetBytes(get(service.MonitorSyncPath+"/config/upstreams").body, "data.teamAvailable").Bool())
	require.Equal(t, "[]", gjson.GetBytes(get(teamPath).body, "data").Raw)
	invalid := f.json(t, "PUT", teamPath, token.AccessToken, map[string]any{"action": "save", "key": "test-password", "config": map[string]any{"name": "test", "address": "http://invalid", "mode": "sub2api"}})
	require.Equal(t, 422, invalid.status)
	require.NotContains(t, string(invalid.body), "test-password")
	require.JSONEq(t, `{"revision":0,"items":[]}`, gjson.GetBytes(get(path).body, "data").Raw)
	put := func(revision int, items string) mcpOAuthHTTPResult {
		return f.json(t, "PUT", path, token.AccessToken, map[string]any{"revision": revision, "items": json.RawMessage(items)})
	}
	const items = `[{"config":{"name":"test-host"},"key":"test-password"}]`
	saved := put(0, items)
	require.Equal(t, 200, saved.status, string(saved.body))
	require.NotContains(t, string(saved.body), "test-password")
	require.Equal(t, 409, put(0, "[]").status)
	var encrypted string
	require.NoError(t, db.QueryRow("SELECT ciphertext FROM monitor_configs").Scan(&encrypted))
	require.NotContains(t, encrypted, "test-host")
	require.NotContains(t, encrypted, "test-password")
	restored := get(path)
	require.Equal(t, "no-store", restored.header.Get("Cache-Control"))
	require.JSONEq(t, items, gjson.GetBytes(restored.body, "data.items").Raw)
	require.Equal(t, "[]", gjson.GetBytes(get(service.MonitorSyncPath+"/config/upstreams").body, "data.items").Raw)
	other, err := store.Load(t.Context(), 8, "servers")
	require.NoError(t, err)
	require.Empty(t, other.Items)
	_, err = db.Exec("INSERT INTO monitor_configs VALUES (8,'servers',1,?)", encrypted)
	require.NoError(t, err)
	_, err = store.Load(t.Context(), 8, "servers")
	require.Error(t, err)
	require.Equal(t, 200, put(1, "[]").status)
	require.Equal(t, 409, put(1, items).status)
	require.Equal(t, "[]", gjson.GetBytes(get(path).body, "data.items").Raw)
	refresh := f.form(t, "/api/v1/mcp/oauth/token", url.Values{"grant_type": {"refresh_token"}, "client_id": {client.ClientID}, "refresh_token": {token.RefreshToken}})
	require.Equal(t, service.MonitorSyncScope, gjson.GetBytes(refresh.body, "scope").String())
}
