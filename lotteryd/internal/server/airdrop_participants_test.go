package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
	"lotteryd/internal/sub2api"
)

func TestAirdropParticipantsRouteRequiresAdminAndValidPagination(t *testing.T) {
	h := New(nil, "participants-test", "test").Handler()
	for _, role := range []string{"", "user", "admin"} {
		r := httptest.NewRequest("GET", "/v1/admin/airdrops/1/participants?page=0", nil)
		if role != "" {
			r.Header.Set("Authorization", "Bearer "+signJWT("participants-test", 2, role))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		require.Equal(t, map[string]int{"": 401, "user": 403, "admin": 400}[role], w.Code)
	}
	for _, path := range []string{"/v1/admin/airdrops/0/participants", "/v1/admin/airdrops/1/participants?page=1000001", "/v1/admin/airdrops/1/participants?page=text"} {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer "+signJWT("participants-test", 2, "admin"))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		require.Equal(t, 400, w.Code)
	}
}

func TestAirdropParticipantsIncludesEmailNotesAndCounts(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	ctx := context.Background()
	item, err := e.app.Store.UpsertItem("participant-test", "Supply", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	c, err := e.app.Store.SaveAirdrop(ctx, lottery.AirdropConfig{Name: "Participants", Enabled: true, Mode: "daily", StartTime: "00:00", EndTime: "23:59", StaySeconds: 60, Prizes: []lottery.AirdropPrize{{ItemID: item, Quantity: 1, Probability: 1000000}}})
	require.NoError(t, err)
	require.NoError(t, e.app.Store.SyncAirdrops(ctx, time.Now()))
	tx, err := e.app.Store.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`INSERT INTO airdrop_claims(run_id,user_id,attempt_id,result) SELECT id,2,'win','{"won":true}' FROM airdrop_runs WHERE config_id=$1`, c.ID)
	require.NoError(t, err)
	_, err = tx.Exec(`INSERT INTO airdrop_claims(run_id,user_id,attempt_id,result) SELECT id,2,'empty','{"won":false}' FROM airdrop_runs WHERE config_id=$1`, c.ID)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	admin := signJWT(e.secret, 2, "admin")
	upstreamFails := false
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/v1/admin/users/2", r.URL.Path)
		require.Equal(t, "Bearer "+admin, r.Header.Get("Authorization"))
		if upstreamFails {
			w.WriteHeader(500)
			return
		}
		fmt.Fprint(w, `{"code":0,"data":{"id":2,"email":"user2@example.test","notes":"空投测试备注"}}`)
	}))
	defer upstream.Close()
	e.app.Sub2API = sub2api.NewClient(upstream.URL, "")
	path := fmt.Sprintf("/v1/admin/airdrops/%d/participants", c.ID)
	response := e.req(t, "GET", path, admin, nil)
	require.Equal(t, "no-store", response.Header.Get("Cache-Control"))
	result := mustJSON(t, response)
	require.EqualValues(t, 1, result["total"])
	users := result["items"].([]any)
	require.Len(t, users, 1)
	require.Equal(t, "user2@example.test", users[0].(map[string]any)["email"])
	require.Equal(t, "空投测试备注", users[0].(map[string]any)["notes"])
	require.EqualValues(t, 2, users[0].(map[string]any)["search_count"])
	require.EqualValues(t, 1, users[0].(map[string]any)["win_count"])
	upstreamFails = true
	response = e.req(t, "GET", path, admin, nil)
	defer response.Body.Close()
	require.Equal(t, 502, response.StatusCode)
}
