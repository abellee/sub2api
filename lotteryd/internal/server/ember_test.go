package server

import (
	"encoding/json"
	"fmt"
	"lotteryd/internal/app"
	"lotteryd/internal/sub2api"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store"
)

func TestEmberInvitationExit(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	user := signJWT(e.secret, 2, "user")
	admin := signJWT(e.secret, 2, "admin")
	rules := []lottery.ConditionDef{{Dimension: lottery.DimensionHistoricalRecharge, Threshold: 10, BonusMode: lottery.BonusNone}}
	preview := map[string]any{"condition_match": "all", "conditions": rules}
	checkCode := func(method, path, token string, body any, status int) {
		t.Helper()
		resp := e.req(t, method, path, token, body)
		defer resp.Body.Close()
		require.Equal(t, status, resp.StatusCode)
	}
	checkCode("POST", "/v1/admin/ember/preview", user, preview, 403)
	result := mustJSON(t, e.req(t, "POST", "/v1/admin/ember/preview", admin, preview))
	require.Equal(t, false, result["eligible"])
	require.Len(t, result["results"], 1)
	create := func(prize string, start, end time.Time) (int64, string) {
		id, err := e.app.Store.CreateActivity(&lottery.Activity{Name: "余烬回响", StartsAt: start, DrawsAt: end, ConditionMatch: lottery.MatchAll, Conditions: rules, Prizes: []lottery.Prize{{Name: "余额", PrizeType: prize, Value: 1, Stock: 1, Weight: 1}}})
		require.NoError(t, err)
		return id, fmt.Sprintf("/v1/activities/%d/ember", id)
	}
	now := time.Now()
	start, end := now.Add(-time.Hour), now.Add(time.Hour)
	id, path := create(lottery.PrizeEmberBalance, start, end)
	inspect := func() map[string]any {
		info := mustJSON(t, e.req(t, "GET", path, user, nil))
		require.NotEmpty(t, info["server_time"])
		return info["activity"].(map[string]any)
	}
	require.Equal(t, false, inspect()["eligible"])
	e.fake.recharged[2] = 12
	require.Equal(t, true, inspect()["eligible"])
	require.Len(t, inspect()["conditions"], 1)
	checkCode("POST", path+"/exit", "", nil, 401)
	for range 2 {
		mustJSON(t, e.req(t, "POST", path+"/exit", user, nil))
	}
	require.Contains(t, inspect()["eligible_reason"], "无法再次参与")
	require.Equal(t, false, inspect()["eligible"])
	require.ErrorIs(t, e.app.Store.AddParticipant(id, 2, "user2@test.com", 1, 0), store.ErrParticipantRemoved)
	next, nextPath := create(lottery.PrizeEmberBalance, start, end)
	require.NoError(t, e.app.Store.AddParticipant(next, 2, "user2@test.com", 1, 0))
	mustJSON(t, e.req(t, "POST", nextPath+"/exit", user, nil))
	count, err := e.app.Store.CountParticipants(next)
	require.NoError(t, err)
	require.Zero(t, count)
	drawnID, drawnPath := create(lottery.PrizeEmberBalance, start, end)
	require.NoError(t, e.app.Store.AddParticipant(drawnID, 2, "user2@test.com", 1, 0))
	_, err = e.app.Store.DrawActivity(drawnID)
	require.NoError(t, err)
	checkCode("POST", drawnPath+"/exit", user, nil, 409)
	winner := mustJSON(t, e.req(t, "GET", drawnPath, user, nil))["activity"].(map[string]any)
	require.NotNil(t, winner["won"])
	_, other := create(lottery.PrizeBalance, start, end)
	checkCode("GET", other, user, nil, 404)
	checkCode("POST", other+"/exit", user, nil, 404)
	_, expired := create(lottery.PrizeEmberBalance, start, now)
	checkCode("POST", expired+"/exit", user, nil, 409)
	_, future := create(lottery.PrizeEmberBalance, end, end.Add(time.Hour))
	checkCode("POST", future+"/exit", user, nil, 409)
}

func TestEmberCountdown(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	now := time.Now()
	create := func(prize string, conditions ...lottery.ConditionDef) int64 {
		id, err := e.app.Store.CreateActivity(&lottery.Activity{Name: "预告", StartsAt: now.Add(time.Hour), DrawsAt: now.Add(2 * time.Hour), ConditionMatch: lottery.MatchAll, Conditions: conditions, Prizes: []lottery.Prize{{Name: "余额", PrizeType: prize, Value: 1, Stock: 1, Weight: 1}}})
		require.NoError(t, err)
		return id
	}
	create(lottery.PrizeBalance)
	lockedID := create(lottery.PrizeEmberBalance, lottery.ConditionDef{Dimension: lottery.DimensionHistoricalRecharge, Threshold: 10, BonusMode: lottery.BonusNone})
	id := create(lottery.PrizeEmberBalance)
	ctx := app.WithUserUsageBearer(t.Context(), 2, signJWT(e.secret, 2, "user"))
	ordinary, err := e.app.EligibilityList(ctx, 2, "user2@test.com", nil)
	require.NoError(t, err)
	require.Empty(t, ordinary)
	views, err := e.app.PromptList(ctx, 2, "user2@test.com", nil, nil, true)
	require.NoError(t, err)
	require.Len(t, views, 2)
	hub := newWSHub(nil)
	c := &wsClient{send: make(chan []byte, 4)}
	require.True(t, hub.sendLottery(c, views))
	require.Len(t, c.send, 1)
	var msg wsOutMessage
	require.NoError(t, json.Unmarshal(<-c.send, &msg))
	require.Equal(t, "ember_state", msg.Type)
	require.NotNil(t, msg.ServerTime)
	states := map[int64]bool{}
	for _, run := range msg.Embers {
		states[run.ID] = run.Eligible
	}
	require.Equal(t, map[int64]bool{id: true, lockedID: false}, states)
	require.Empty(t, c.lastIDs)
	require.True(t, hub.sendLottery(c, views))
	require.Empty(t, c.send)
	require.True(t, hub.sendLottery(c, nil))
	require.Len(t, c.send, 1)
	var cancelled wsOutMessage
	require.NoError(t, json.Unmarshal(<-c.send, &cancelled))
	require.Equal(t, "ember_state", cancelled.Type)
	require.Empty(t, cancelled.Embers)
	count, err := e.app.Store.CountParticipants(id)
	require.NoError(t, err)
	require.Zero(t, count)
}

func TestEmberRechargeUpdatesInvitation(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	e.app.Cfg.InternalToken = "test-only"
	ctx := t.Context()
	now := time.Now().In(lottery.Beijing())
	start := now.Add(-time.Hour)
	config := lottery.AirdropConfig{
		Name: "余烬回响", Effect: "ember-echo", Enabled: true, Mode: "once", Timing: "fixed",
		Date: start.Format("2006-01-02"), StartTime: start.Format("15:04"), EndTime: now.Add(time.Hour).Format("15:04"), StaySeconds: 60,
		Audience: "users", UserIDs: []int64{2},
		Conditions: []lottery.ConditionDef{{Dimension: lottery.DimensionHistoricalRecharge, Threshold: 20, BonusMode: lottery.BonusNone}},
		Rewards:    &lottery.EmberRewards{Budget: 1, Ranges: []lottery.EmberRange{{Min: 1, Max: 1, Probability: 100}}},
	}
	for _, mode := range []string{lottery.VisibilityAll, lottery.VisibilityEligible} {
		config.Visibility.Mode = mode
		_, err := e.app.Store.SaveAirdrop(ctx, config)
		require.NoError(t, err)
	}
	require.NoError(t, e.app.Store.SyncAirdrops(ctx, now))
	user := signJWT(e.secret, 2, "user")
	hub := New(e.app, e.secret, "test").wsHub
	client := &wsClient{userID: 2, email: "user2@test.com", bearer: user, send: make(chan []byte, 4)}
	hub.add(client)
	push := func() []emberRun {
		t.Helper()
		hub.broadcastAirdrops(ctx)
		require.Len(t, client.send, 1)
		msg := readQueuedWSMessage(t, client)
		require.Equal(t, "airdrop_state", msg.Type)
		require.Empty(t, msg.Airdrops)
		return msg.Embers
	}
	e.fake.recharged[2] = 19
	runs := push()
	require.Len(t, runs, 1)
	require.False(t, runs[0].Eligible)
	path := fmt.Sprintf("/v1/embers/%d", runs[0].ID)
	resp := e.req(t, "POST", path+"/open", user, nil)
	resp.Body.Close()
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
	hub.broadcastAirdrops(ctx)
	require.Empty(t, client.send)
	e.fake.recharged[2] = 20
	runs = push()
	require.Len(t, runs, 2)
	for _, run := range runs {
		require.True(t, run.Eligible)
	}
	require.Equal(t, true, mustJSON(t, e.req(t, "GET", path, user, nil))["activity"].(map[string]any)["eligible"])
	editedPath := fmt.Sprintf("/v1/embers/%d", runs[0].ID)
	c, err := e.app.Store.AirdropConfig(ctx, runs[0].ID)
	require.NoError(t, err)
	c.Conditions = nil
	_, err = e.app.Store.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	updated := push()
	require.Equal(t, runs[0].ID, updated[0].ID)
	require.True(t, updated[0].Eligible)
	require.NotEqual(t, runs[0].Version, updated[0].Version)
	view := mustJSON(t, e.req(t, "GET", editedPath, user, nil))["activity"].(map[string]any)
	require.Empty(t, view["conditions"])
	require.Equal(t, updated[0].Version, view["ember_version"])
	require.Equal(t, float64(1), view["ember_budget"])
	mustJSON(t, e.req(t, "POST", path+"/exit", user, nil))
	require.Len(t, push(), 1)
}

func TestScheduledEmber(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	ctx := t.Context()
	admin, user := signJWT(e.secret, 2, "admin"), signJWT(e.secret, 2, "user")
	var calls int
	payout := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/internal/ember/payout" {
			t.Errorf("unexpected %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["user_id"] != float64(2) || body["amount"] != "0.25" || body["winner_id"] == nil {
			t.Errorf("unexpected payout %v", body)
		}
		calls++
		if calls == 1 {
			w.WriteHeader(503)
			return
		}
		writeEnv(w, map[string]bool{"ok": true})
	}))
	defer payout.Close()
	e.app.Cfg.InternalToken = "test-only"
	now := time.Now().In(lottery.Beijing())
	start := now.Add(-time.Hour)
	config := lottery.AirdropConfig{Effect: "ember-echo", Name: "余烬回响", Mode: "once", Timing: "fixed", Date: start.Format("2006-01-02"), StartTime: start.Format("15:04"), EndTime: now.Add(time.Hour).Format("15:04"), StaySeconds: 60, Rewards: &lottery.EmberRewards{Budget: 0.25, Ranges: []lottery.EmberRange{{Min: 0.25, Max: 0.25, Probability: 100}}}}
	create := mustJSON(t, e.req(t, "POST", "/v1/admin/embers", admin, config))
	config.ID = int64(create["id"].(float64))
	url := fmt.Sprintf("/v1/admin/embers/%d", config.ID)
	require.NoError(t, e.app.Store.SyncAirdrops(ctx, now))
	list, err := e.app.Store.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Empty(t, list)
	require.Empty(t, mustJSON(t, e.req(t, "GET", "/v1/admin/airdrops", admin, nil))["airdrops"])
	config.Enabled = true
	mustJSON(t, e.req(t, "PUT", url, admin, config))
	require.NoError(t, e.app.Store.SyncAirdrops(ctx, now))
	list, err = e.app.ActiveAirdrops(ctx, 2, "user2@test.com", nil)
	require.NoError(t, err)
	require.Len(t, list, 1)
	hub := New(e.app, e.secret, "test").wsHub
	client := &wsClient{userID: 2, send: make(chan []byte, 4)}
	hub.sendAirdrops(client, list)
	msg := readQueuedWSMessage(t, client)
	require.Len(t, msg.Embers, 1)
	require.Empty(t, msg.Airdrops)
	run := list[0].ID
	path := fmt.Sprintf("/v1/embers/%d", run)
	require.Equal(t, true, mustJSON(t, e.req(t, "GET", path, user, nil))["activity"].(map[string]any)["eligible"])
	resp := e.req(t, "POST", fmt.Sprintf("/v1/airdrops/%d/claim", run), user, nil)
	resp.Body.Close()
	require.NotEqual(t, 200, resp.StatusCode)
	config.Enabled = false
	mustJSON(t, e.req(t, "PUT", url, admin, config))
	resp = e.req(t, "POST", path+"/open", user, nil)
	resp.Body.Close()
	require.Equal(t, 409, resp.StatusCode)
	config.Enabled = true
	mustJSON(t, e.req(t, "PUT", url, admin, config))
	e.app.Sub2API = sub2api.NewClient(payout.URL, "test")
	for _, paid := range []bool{false, true, true} {
		receipt := mustJSON(t, e.req(t, "POST", path+"/open", user, nil))
		require.Equal(t, float64(25), receipt["amount_cents"])
		require.Equal(t, paid, receipt["paid"])
		if !paid {
			tx, err := e.app.Store.Begin()
			require.NoError(t, err)
			_, err = tx.Exec(`UPDATE airdrop_claims SET created_at=now()-interval '1 minute' WHERE run_id=$1 AND user_id=2`, run)
			require.NoError(t, err)
			require.NoError(t, tx.Commit())
			e.app.RetryEmberPayments(ctx)
			require.Equal(t, 2, calls)
		}
	}
	require.Equal(t, 2, calls)
	list, err = e.app.ActiveAirdrops(ctx, 2, "user2@test.com", nil)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.EqualValues(t, 1, list[0].DrawCount)
	mustJSON(t, e.req(t, "DELETE", url, admin, nil))
}
