package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/sub2api"
)

func TestInventoryRoutesRequireOwnerOrAdminAndStrictInput(t *testing.T) {
	h := New(nil, "inventory-test", "test").Handler()
	for _, route := range []struct{ method, path string }{{"GET", "/v1/me/items"}, {"GET", "/v1/me/items/effects"}, {"POST", "/v1/me/items/discard"}, {"POST", "/v1/me/items/activate"}, {"GET", "/v1/admin/users/2/items"}, {"POST", "/v1/admin/users/2/items"}} {
		for _, role := range []string{"", "user"} {
			if role == "user" && strings.HasPrefix(route.path, "/v1/me/items") {
				continue
			}
			r := httptest.NewRequest(route.method, route.path, nil)
			if role != "" {
				r.Header.Set("Authorization", "Bearer "+signJWT("inventory-test", 2, role))
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if role == "" {
				require.Equal(t, 401, w.Code)
			} else {
				require.Equal(t, 403, w.Code)
			}
		}
	}
	for _, body := range []string{`{}`, `{"operation":"grant","item_id":1,"quantity":0}`, `{"table":"user_items"}`, `{} {}`} {
		r := httptest.NewRequest("POST", "/v1/admin/users/2/items", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+signJWT("inventory-test", 2, "admin"))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		require.Equal(t, 400, w.Code)
	}
}

func TestActivateInventoryStrictOwnerInputAndDisabledSettlement(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	user := signJWT(e.secret, 2, "user")
	id, err := e.app.Store.UpsertItem("enable", "Enable", "", "grant_points", `{"points":3}`)
	require.NoError(t, err)
	require.NoError(t, e.app.Store.AddUserItems(2, id, 1))
	tx, err := e.app.Store.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE items SET use_mode='active' WHERE id=$1`, id)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	for _, body := range []string{`{}`, `{} {}`, `{"request_id":"bad","item_id":1}`, `{"request_id":"12345678-1234-1234-1234-123456789010","item_id":1,"batch_id":-1}`, `{"request_id":"12345678-1234-1234-1234-123456789010","item_id":1,"user_id":3}`} {
		req := httptest.NewRequest("POST", "/v1/me/items/activate", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+user)
		w := httptest.NewRecorder()
		New(e.app, e.secret, "test").Handler().ServeHTTP(w, req)
		require.Equal(t, 400, w.Code)
	}
	body := map[string]any{"request_id": "12345678-1234-1234-1234-123456789011", "item_id": id, "batch_id": 0}
	for i := range 2 {
		data := mustJSON(t, e.req(t, "POST", "/v1/me/items/activate?user_id=3", user, body))
		require.Equal(t, i == 0, data["applied"])
	}
	data := mustJSON(t, e.req(t, "GET", "/v1/me/items", user, nil))
	items := data["items"].([]any)
	require.True(t, items[0].(map[string]any)["using"].(bool))
	e.app.Cfg.DisableSettlement = true
	resp := e.req(t, "POST", "/v1/me/items/activate", user, body)
	require.Equal(t, 403, resp.StatusCode)
	resp.Body.Close()
}

func TestDiscardInventoryOnlyAffectsOwnerExpiredStock(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	user := signJWT(e.secret, 2, "user")
	id, err := e.app.Store.UpsertItem("gift", "Gift", "", "", "{}")
	require.NoError(t, err)
	for _, userID := range []int64{2, 3} {
		require.NoError(t, e.app.Store.AddUserItems(userID, id, 3))
		require.NoError(t, e.app.Store.UseUserItem(userID, id, 2, "test", "expired", "", nil))
	}
	for _, body := range []string{`{}`, `{} {}`, `{"request_id":"bad","item_id":1,"quantity":1}`, `{"request_id":"12345678-1234-1234-1234-123456789010","item_id":1,"quantity":0}`, `{"request_id":"12345678-1234-1234-1234-123456789010","item_id":1,"quantity":1,"user_id":3}`} {
		r, err := http.NewRequest("POST", e.srv.URL+"/v1/me/items/discard", strings.NewReader(body))
		require.NoError(t, err)
		r.Header.Set("Authorization", "Bearer "+user)
		resp, err := e.srv.Client().Do(r)
		require.NoError(t, err)
		require.Equal(t, 400, resp.StatusCode)
		resp.Body.Close()
	}
	body := map[string]any{"request_id": "12345678-1234-1234-1234-123456789010", "item_id": id, "quantity": 2}
	for i := range 2 {
		data := mustJSON(t, e.req(t, "POST", "/v1/me/items/discard?user_id=3", user, body))
		require.Equal(t, i == 0, data["applied"])
	}
	data := mustJSON(t, e.req(t, "GET", "/v1/me/items", user, nil))
	require.Len(t, data["items"], 1)
	require.EqualValues(t, 1, data["total_quantity"])
	data = mustJSON(t, e.req(t, "GET", "/v1/me/items", signJWT(e.secret, 3, "user"), nil))
	require.Len(t, data["items"], 2)
	body["quantity"] = 1
	resp := e.req(t, "POST", "/v1/me/items/discard", user, body)
	require.Equal(t, 409, resp.StatusCode)
	resp.Body.Close()
	body["request_id"] = "12345678-1234-1234-1234-123456789011"
	resp = e.req(t, "POST", "/v1/me/items/discard", user, body)
	require.Equal(t, 409, resp.StatusCode)
	resp.Body.Close()
	e.app.Cfg.DisableSettlement = true
	resp = e.req(t, "POST", "/v1/me/items/discard", user, body)
	require.Equal(t, 403, resp.StatusCode)
	resp.Body.Close()
}

func TestInventoryGiftDeleteAndEnabledCatalog(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	admin, user := signJWT(e.secret, 2, "admin"), signJWT(e.secret, 2, "user")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/v1/admin/users/2", r.URL.Path)
		require.Equal(t, "Bearer "+admin, r.Header.Get("Authorization"))
		fmt.Fprint(w, `{"code":0,"data":{"id":2}}`)
	}))
	defer upstream.Close()
	e.app.Sub2API = sub2api.NewClient(upstream.URL, "")
	id, err := e.app.Store.UpsertItem("gift", "Gift", "", "", "{}")
	require.NoError(t, err)
	disabled, err := e.app.Store.UpsertItem("disabled", "Disabled", "", "", "{}")
	require.NoError(t, err)
	tx, err := e.app.Store.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE items SET status='disabled' WHERE id=$1`, disabled)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	data := mustJSON(t, e.req(t, "GET", "/v1/admin/points/items?status=active", admin, nil))
	require.Len(t, data["items"], 1)
	body := map[string]any{"request_id": "12345678-1234-1234-1234-123456789001", "operation": "grant", "item_id": id, "quantity": 3}
	for i := range 2 {
		data = mustJSON(t, e.req(t, "POST", "/v1/admin/users/2/items", admin, body))
		require.Equal(t, i == 0, data["applied"])
	}
	data = mustJSON(t, e.req(t, "GET", "/v1/me/items?user_id=999", user, nil))
	require.EqualValues(t, 3, data["total_quantity"])
	raw, err := json.Marshal(data)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "params_json")
	require.NotContains(t, string(raw), "request_id")
	data = mustJSON(t, e.req(t, "GET", "/v1/admin/users/2/items", admin, nil))
	require.EqualValues(t, 3, data["total_quantity"])
	body["request_id"] = "12345678-1234-1234-1234-123456789002"
	body["operation"] = "delete"
	body["quantity"] = 2
	mustJSON(t, e.req(t, "POST", "/v1/admin/users/2/items", admin, body))
	data = mustJSON(t, e.req(t, "GET", "/v1/me/items", user, nil))
	require.EqualValues(t, 1, data["total_quantity"])
	body["request_id"] = "12345678-1234-1234-1234-123456789003"
	body["operation"] = "grant"
	body["item_id"] = disabled
	resp := e.req(t, "POST", "/v1/admin/users/2/items", admin, body)
	require.Equal(t, 400, resp.StatusCode)
	resp.Body.Close()
	for _, query := range []string{"page=0", "page_size=51", "page=abc"} {
		resp = e.req(t, "GET", "/v1/me/items?"+query, user, nil)
		require.Equal(t, 400, resp.StatusCode)
		resp.Body.Close()
	}
}
