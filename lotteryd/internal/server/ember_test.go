package server

import (
	"encoding/json"
	"fmt"
	"lotteryd/internal/app"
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
	create(lottery.PrizeEmberBalance, lottery.ConditionDef{Dimension: lottery.DimensionHistoricalRecharge, Threshold: 10, BonusMode: lottery.BonusNone})
	id := create(lottery.PrizeEmberBalance)
	ctx := app.WithUserUsageBearer(t.Context(), 2, signJWT(e.secret, 2, "user"))
	ordinary, err := e.app.EligibilityList(ctx, 2, "user2@test.com", nil)
	require.NoError(t, err)
	require.Empty(t, ordinary)
	views, err := e.app.PromptList(ctx, 2, "user2@test.com", nil, nil, true)
	require.NoError(t, err)
	require.Len(t, views, 1)
	require.Equal(t, id, views[0].ID)
	hub := newWSHub(nil)
	c := &wsClient{send: make(chan []byte, 4)}
	require.True(t, hub.sendLottery(c, views))
	require.Len(t, c.send, 1)
	var msg wsOutMessage
	require.NoError(t, json.Unmarshal(<-c.send, &msg))
	require.Equal(t, "ember_state", msg.Type)
	require.NotNil(t, msg.ServerTime)
	require.Len(t, msg.Embers, 1)
	require.Equal(t, id, msg.Embers[0].ID)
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
