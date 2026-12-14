package server

import (
	"fmt"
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
