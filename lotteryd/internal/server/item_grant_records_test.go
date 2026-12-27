package server

import (
	"fmt"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/sub2api"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestItemGrantRecordRoutesRejectNonAdminsAndInvalidPages(t *testing.T) {
	h := New(nil, "records-test", "test").Handler()
	for _, path := range []string{"/v1/admin/points/items/grants", "/v1/admin/airdrops/1/grants"} {
		for _, role := range []string{"", "user", "admin", "developer"} {
			url := path
			if role == "admin" || role == "developer" {
				url += "?page=0"
			}
			r := httptest.NewRequest("GET", url, nil)
			if role != "" {
				r.Header.Set("Authorization", "Bearer "+signJWT("records-test", 2, role))
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			expected := map[string]int{"": 401, "user": 403, "admin": 400, "developer": 400}[role]
			require.Equal(t, expected, w.Code)
		}
	}
}

func TestItemGrantRecordsIncludeEmailAndNotesAndResolveEachUserOnce(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	admin := signJWT(e.secret, 2, "admin")
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/v1/admin/users/2", r.URL.Path)
		require.Equal(t, "Bearer "+admin, r.Header.Get("Authorization"))
		calls++
		fmt.Fprint(w, `{"code":0,"data":{"id":2,"email":"user2@example.test","notes":"测试备注"}}`)
	}))
	defer upstream.Close()
	e.app.Sub2API = sub2api.NewClient(upstream.URL, "")
	id, err := e.app.Store.UpsertItem("history", "History", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	for range 21 {
		require.NoError(t, e.app.Store.AddUserItems(2, id, 1))
	}
	data := mustJSON(t, e.req(t, "GET", "/v1/admin/points/items/grants", admin, nil))
	require.EqualValues(t, 21, data["total"])
	require.EqualValues(t, 20, data["page_size"])
	records := data["items"].([]any)
	require.Len(t, records, 20)
	require.Equal(t, "user2@example.test", records[0].(map[string]any)["email"])
	require.Equal(t, "测试备注", records[0].(map[string]any)["notes"])
	require.Equal(t, 1, calls)
}
