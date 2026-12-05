package server

import (
	"context"
	"fmt"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
	"net/http"
	"testing"
	"time"
)

func TestTargetedAirdropCannotLeakThroughHTTPWebSocketOrClaim(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	ctx := context.Background()
	item, err := e.app.Store.UpsertItem("private-airdrop", "Resource", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	c, err := e.app.Store.SaveAirdrop(ctx, lottery.AirdropConfig{Name: "Private supply", Enabled: true, Audience: "users", UserIDs: []int64{999}, Mode: "once", Date: time.Now().In(lottery.Beijing()).Format("2006-01-02"), StartTime: "00:00", EndTime: "23:59", StaySeconds: 60, Prizes: []lottery.AirdropPrize{{ItemID: item, Quantity: 1, Probability: 1000000}}})
	require.NoError(t, err)
	require.NoError(t, e.app.Store.SyncAirdrops(ctx, time.Now()))
	tx, err := e.app.Store.Begin()
	require.NoError(t, err)
	var runID int64
	require.NoError(t, tx.QueryRow(`UPDATE airdrop_runs SET starts_at=clock_timestamp()-INTERVAL '1 second',ends_at=clock_timestamp()+INTERVAL '1 minute' WHERE config_id=$1 RETURNING id`, c.ID).Scan(&runID))
	require.NoError(t, tx.Commit())
	token := signJWT(e.secret, 2, "user")
	list := mustJSON(t, e.req(t, "GET", "/v1/airdrops?user_id=999", token, nil))
	require.Empty(t, list["airdrops"])
	response := e.req(t, "POST", fmt.Sprintf("/v1/airdrops/%d/claim?user_id=999", runID), token, nil)
	require.Equal(t, http.StatusConflict, response.StatusCode)
	response.Body.Close()
	sv := New(e.app, e.secret, "test")
	hub := sv.wsHub
	client := &wsClient{userID: 2, airdropState: "stale", send: make(chan wsOutMessage, 4)}
	hub.clients[client] = struct{}{}
	hub.broadcastAirdrops(ctx)
	require.Len(t, client.send, 1)
	message := <-client.send
	require.Equal(t, "airdrop_state", message.Type)
	require.Empty(t, message.Airdrops)
	require.NotEqual(t, "[]", hub.airdropGlobalState)
}

func TestAirdropRoutesAuthorizeConfigurationAndUseServerExpiry(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	admin, user := signJWT(e.secret, 2, "admin"), signJWT(e.secret, 2, "user")
	item, err := e.app.Store.UpsertItem("api-drop", "Item", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	body := map[string]any{"name": "API drop", "enabled": true, "mode": "daily", "start_time": "00:00", "end_time": "23:59", "stay_seconds": 60, "notify_start": []string{"browser"}, "notify_end": []string{"group"}, "prizes": []map[string]any{{"item_id": item, "quantity": 1, "probability": 1000000}}}
	resp := e.req(t, "POST", "/v1/admin/airdrops", user, body)
	require.Equal(t, 403, resp.StatusCode)
	resp.Body.Close()
	created := mustJSON(t, e.req(t, "POST", "/v1/admin/airdrops", admin, body))
	id := int64(created["id"].(float64))
	list := mustJSON(t, e.req(t, "GET", "/v1/airdrops", user, nil))
	require.NotEmpty(t, list["server_time"])
	require.NoError(t, e.app.Store.SyncAirdrops(context.Background(), time.Now()))
	tx, err := e.app.Store.Begin()
	require.NoError(t, err)
	var runID int64
	require.NoError(t, tx.QueryRow(`UPDATE airdrop_runs SET starts_at=clock_timestamp()-INTERVAL '1 second',ends_at=clock_timestamp()+INTERVAL '1 minute' WHERE config_id=$1 AND day=$2 RETURNING id`, id, time.Now().In(time.FixedZone("CST", 8*3600)).Format("2006-01-02")).Scan(&runID))
	require.NoError(t, tx.Commit())
	path := fmt.Sprintf("/v1/airdrops/%d/claim", runID)
	for range 2 {
		receipt := mustJSON(t, e.req(t, "POST", path+"?user_id=99", user, nil))
		require.True(t, receipt["won"].(bool))
	}
	page, err := e.app.Store.Inventory(context.Background(), 2, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, page.TotalQuantity)
	e.app.Cfg.DisableSettlement = true
	resp = e.req(t, "POST", path, user, nil)
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
	resp.Body.Close()
	e.app.Cfg.DisableSettlement = false
	list = mustJSON(t, e.req(t, "GET", "/v1/airdrops", user, nil))
	require.Empty(t, list["airdrops"])
}
