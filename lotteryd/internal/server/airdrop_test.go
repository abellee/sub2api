package server

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
	"lotteryd/internal/push"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAirdropPublicationImmediatelyNotifiesSelectedUser(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	item, err := e.app.Store.UpsertItem("preview-supply", "Resource", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	messages := make(chan push.Message, 2)
	notifier := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg push.Message
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			t.Error(err)
			return
		}
		messages <- msg
		_, _ = w.Write([]byte(`{"notified":1}`))
	}))
	defer notifier.Close()
	e.app.Push = push.New(notifier.URL, "test")
	sv := New(e.app, e.secret, "test")
	api := testEnv{srv: httptest.NewServer(sv.Handler())}
	defer api.srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go sv.RunWSHub(ctx)
	admin := signJWT(e.secret, 2, "admin")
	arrival := time.Now().In(lottery.Beijing()).Add(30 * time.Minute).Truncate(time.Minute)
	c := lottery.AirdropConfig{Name: "冬日补给", Audience: "users", UserIDs: []int64{2}, Mode: "once", Timing: "fixed", Date: arrival.Format("2006-01-02"), StartTime: arrival.Format("15:04"), EndTime: arrival.Add(time.Hour).Format("15:04"), StaySeconds: 60, NotifyPreview: []string{"browser"}, NotifyStart: []string{"browser"}, Prizes: []lottery.AirdropPrize{{ItemID: item, Quantity: 1}}}
	created := mustJSON(t, api.req(t, "POST", "/v1/admin/airdrops", admin, c))
	list, err := e.app.Store.DueAirdropNotifications(ctx, time.Now())
	require.NoError(t, err)
	require.Empty(t, list)
	c.Enabled = true
	path := fmt.Sprintf("/v1/admin/airdrops/%d", int64(created["id"].(float64)))
	mustJSON(t, api.req(t, "PUT", path, admin, c))
	select {
	case msg := <-messages:
		require.Equal(t, "TokenFree 空投预告", msg.Title)
		require.Contains(t, msg.Body, arrival.Format("1月2日 15:04:05"))
		require.Contains(t, msg.Body, "分钟后抵达")
		require.Contains(t, msg.DedupeKey, ":preview:browser")
		require.Equal(t, []int64{2}, msg.UserIDs)
		require.Nil(t, msg.GroupNotification)
	case <-time.After(3 * time.Second):
		t.Fatal("publication did not wake the notification worker")
	}
	tx, err := e.app.Store.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	require.Eventually(t, func() bool {
		var sent bool
		err := tx.QueryRow(`SELECT sent FROM airdrop_push_log WHERE stage='preview' AND channel='browser'`).Scan(&sent)
		return err == nil && sent
	}, 2*time.Second, 10*time.Millisecond, "preview delivery was not recorded")
}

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
	client := &wsClient{userID: 2, airdropState: "stale", send: make(chan []byte, 4)}
	hub.add(client)
	hub.broadcastAirdrops(ctx)
	require.Len(t, client.send, 1)
	message := readQueuedWSMessage(t, client)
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
	require.Len(t, list["airdrops"], 1)
	run := list["airdrops"].([]any)[0].(map[string]any)
	require.EqualValues(t, 1, run["wins"])
	require.EqualValues(t, 1, run["max_wins_per_user"])
	pool := run["prize_pool"].([]any)[0].(map[string]any)
	require.Equal(t, "Item", pool["name"])
	require.Nil(t, pool["remaining_quantity"])
	require.NotContains(t, pool, "probability")
	require.NotContains(t, run, "config")
}

func TestAirdropEntryIsFreeAndSuccessfulOpeningChargesOnce(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	ctx := context.Background()
	item, err := e.app.Store.UpsertItem("entry-item", "Supply", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	_, err = e.app.Store.SaveAirdrop(ctx, lottery.AirdropConfig{Name: "Entry supply", MaxParticipants: 1, Enabled: true, Timing: "fixed", Mode: "once", Date: time.Now().In(lottery.Beijing()).Format("2006-01-02"), StartTime: "00:00", EndTime: "23:59", StaySeconds: 60, Conditions: []lottery.ConditionDef{{Dimension: lottery.DimensionPointsSpend, Threshold: 10, BonusMode: lottery.BonusNone}}, Prizes: []lottery.AirdropPrize{{ItemID: item, Name: "Supply", PrizeType: lottery.PrizeItem, Value: 1, Stock: 1}}})
	require.NoError(t, err)
	require.NoError(t, e.app.Store.SyncAirdrops(ctx, time.Now()))
	token := signJWT(e.secret, 2, "user")
	list := mustJSON(t, e.req(t, "GET", "/v1/airdrops", token, nil))
	runs := list["airdrops"].([]any)
	require.Len(t, runs, 1)
	runID := int64(runs[0].(map[string]any)["id"].(float64))
	path := fmt.Sprintf("/v1/activities/%d/participate?kind=airdrop&stage=", runID)
	missing := e.req(t, "POST", path+"enter", token, nil)
	require.Equal(t, 400, missing.StatusCode)
	missing.Body.Close()
	noFunds := e.req(t, "POST", path+"enter", token, nil, map[string]string{"Idempotency-Key": "entry-1"})
	require.Equal(t, 200, noFunds.StatusCode)
	entry := mustJSON(t, noFunds)
	require.Equal(t, "none", entry["cost"].(map[string]any)["kind"])
	require.Contains(t, entry["search_blocked_reason"], "积分不足")
	blocked := mustJSON(t, e.req(t, "GET", "/v1/airdrops", token, nil))
	require.Contains(t, blocked["airdrops"].([]any)[0].(map[string]any)["search_blocked_reason"], "积分不足")
	_, _, err = e.app.Store.GrantPoints(2, 10, "test", "test", "entry-funds", "", nil)
	require.NoError(t, err)
	for range 2 {
		entry := mustJSON(t, e.req(t, "POST", path+"enter", token, nil, map[string]string{"Idempotency-Key": "entry-1"}))
		require.EqualValues(t, 1, entry["entry_count"])
	}
	balance, err := e.app.Store.GetPointsBalance(2)
	require.NoError(t, err)
	require.EqualValues(t, 10, balance.Balance)
	for range 2 {
		receipt := mustJSON(t, e.req(t, "POST", path+"open", token, nil, map[string]string{"Idempotency-Key": "open-1"}))
		require.True(t, receipt["won"].(bool))
	}
	balance, err = e.app.Store.GetPointsBalance(2)
	require.NoError(t, err)
	require.Zero(t, balance.Balance)
}

func TestAirdropClosedPanelCannotBeRestoredThroughHTTPOrWebSocket(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	ctx := context.Background()
	item, err := e.app.Store.UpsertItem("close-drop", "Supply", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	_, err = e.app.Store.SaveAirdrop(ctx, lottery.AirdropConfig{Name: "Close test", Enabled: true, Timing: "fixed", Mode: "once", Date: time.Now().In(lottery.Beijing()).Format("2006-01-02"), StartTime: "00:00", EndTime: "23:59", StaySeconds: 60, Prizes: []lottery.AirdropPrize{{ItemID: item, Quantity: 1, Probability: 1000000}}})
	require.NoError(t, err)
	require.NoError(t, e.app.Store.SyncAirdrops(ctx, time.Now()))
	token := signJWT(e.secret, 2, "user")
	list := mustJSON(t, e.req(t, "GET", "/v1/airdrops", token, nil))
	runs := list["airdrops"].([]any)
	require.Len(t, runs, 1)
	id := int64(runs[0].(map[string]any)["id"].(float64))
	path := fmt.Sprintf("/v1/activities/%d/participate?kind=airdrop&stage=", id)
	mustJSON(t, e.req(t, "POST", path+"postpone", token, nil))
	require.Equal(t, true, mustJSON(t, e.req(t, "POST", path+"close", token, nil))["closed"])
	list = mustJSON(t, e.req(t, "GET", "/v1/airdrops", token, nil))
	require.Empty(t, list["airdrops"])
	for _, stage := range []string{"enter", "open"} {
		response := e.req(t, "POST", path+stage, token, nil, map[string]string{"Idempotency-Key": "closed-attempt"})
		require.NotEqual(t, http.StatusOK, response.StatusCode)
		response.Body.Close()
	}
	sv := New(e.app, e.secret, "test")
	client := &wsClient{userID: 2, airdropState: "stale", send: make(chan []byte, 4)}
	sv.wsHub.add(client)
	sv.wsHub.broadcastAirdrops(ctx)
	require.Empty(t, readQueuedWSMessage(t, client).Airdrops)
}
