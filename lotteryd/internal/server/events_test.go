package server

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"context"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/store"
)

func TestEventManagementRequiresAdministrator(t *testing.T) {
	handler := New(nil, "events-test", "test").Handler()
	for _, route := range []struct{ method, path string }{{"GET", "/v1/admin/events/catalog"}, {"GET", "/v1/admin/events/rules"}, {"POST", "/v1/admin/events/rules"}, {"PUT", "/v1/admin/events/rules/1"}, {"DELETE", "/v1/admin/events/rules/1"}, {"POST", "/v1/admin/events/rules/1/delete"}, {"GET", "/v1/admin/events/logs"}, {"GET", "/v1/admin/events/executions"}, {"GET", "/v1/admin/events/settings"}, {"PUT", "/v1/admin/events/settings"}} {
		for _, authenticated := range []bool{false, true} {
			req := httptest.NewRequest(route.method, route.path, strings.NewReader(`{}`))
			if authenticated {
				req.Header.Set("Authorization", "Bearer "+signJWT("events-test", 2, "user"))
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			want := http.StatusUnauthorized
			if authenticated {
				want = http.StatusForbidden
			}
			if w.Code != want {
				t.Fatalf("%s %s: got %d want %d", route.method, route.path, w.Code, want)
			}
		}
	}
}

func TestDeleteEventRuleIsSeparateFromLegacyDisable(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	rule, err := e.app.Store.SaveEventRule(context.Background(), store.EventRule{Name: "remove trigger", EventType: "announcement.read", Enabled: true, Probability: 1000000, Recipient: "user", EveryN: 1, Action: store.EventAction{Kind: "grant_points", Points: 1}})
	require.NoError(t, err)
	token := signJWT(e.secret, 2, "admin")
	path := "/v1/admin/events/rules/" + strconv.FormatInt(rule.ID, 10)
	data := mustJSON(t, e.req(t, "DELETE", path, token, nil))
	require.Equal(t, true, data["disabled"])
	rules, err := e.app.Store.ListEventRules(context.Background())
	require.NoError(t, err)
	require.Len(t, rules, 1)
	data = mustJSON(t, e.req(t, "POST", path+"/delete", token, nil))
	require.Equal(t, true, data["deleted"])
	rules, err = e.app.Store.ListEventRules(context.Background())
	require.NoError(t, err)
	require.Empty(t, rules)
}

func TestEventCatalogIsAvailableToAdministratorWithoutRewardExecution(t *testing.T) {
	handler := New(nil, "events-test", "test").Handler()
	req := httptest.NewRequest("GET", "/v1/admin/events/catalog", nil)
	req.Header.Set("Authorization", "Bearer "+signJWT("events-test", 2, "admin"))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "billing.completed") || !strings.Contains(w.Body.String(), "shop.redeemed") {
		t.Fatalf("catalog unavailable: %d", w.Code)
	}
}

func TestEventScopeSettingsDoNotChangeRewardSwitch(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	token := signJWT(e.secret, 2, "admin")
	path := "/v1/admin/events/settings"
	data := mustJSON(t, e.req(t, "GET", path, token, nil))
	require.Equal(t, "all", data["scope"].(map[string]any)["mode"])
	mustJSON(t, e.req(t, "PUT", path, token, map[string]any{"enabled": false}))
	data = mustJSON(t, e.req(t, "PUT", path, token, map[string]any{"scope": map[string]any{"mode": "users", "user_ids": []int64{2}}}))
	require.Equal(t, false, data["enabled"])
	require.Equal(t, []any{float64(2)}, data["scope"].(map[string]any)["user_ids"])
	data = mustJSON(t, e.req(t, "PUT", path, token, map[string]any{"enabled": true}))
	require.Equal(t, "users", data["scope"].(map[string]any)["mode"])
	require.Equal(t, []any{float64(2)}, data["scope"].(map[string]any)["user_ids"])
	for _, scope := range []map[string]any{{"mode": "invalid"}, {"mode": "users", "user_ids": []int64{0}}, {"mode": "users", "user_ids": []string{"2"}}} {
		resp := e.req(t, "PUT", path, token, map[string]any{"scope": scope})
		require.Equal(t, 400, resp.StatusCode)
		resp.Body.Close()
	}
	data = mustJSON(t, e.req(t, "GET", path, token, nil))
	require.Equal(t, []any{float64(2)}, data["scope"].(map[string]any)["user_ids"])
}
