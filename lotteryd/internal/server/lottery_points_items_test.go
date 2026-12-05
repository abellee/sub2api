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

func TestLotteryPointsAndItemFromAdminConfigurationThroughAward(t *testing.T) {
	e := newTestEnv(t)
	defer e.srv.Close()
	admin, user := signJWT(e.secret, 2, "admin"), signJWT(e.secret, 2, "user")
	item, err := e.app.Store.UpsertItem("prize", "Library item", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	tx, err := e.app.Store.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE items SET cover_asset='prize-cover' WHERE id=$1`, item)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	body := sampleActivity(time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	body["conditions"] = []map[string]any{{"dimension": "points_spend", "threshold": 10, "bonus_mode": "none"}}
	body["prizes"] = []map[string]any{{"name": "fake name", "prize_type": "item", "item_id": item, "value": 1, "stock": 3, "weight": 2}}
	created := mustJSON(t, e.req(t, "POST", "/v1/admin/activities", admin, body))
	id := int64(created["id"].(float64))
	path := fmt.Sprintf("/v1/activities/%d/participate", id)
	resp := e.req(t, "POST", path, user, nil)
	require.Equal(t, http.StatusConflict, resp.StatusCode)
	resp.Body.Close()
	_, _, err = e.app.Store.GrantPoints(2, 10, "test", "test", "points", "", nil)
	require.NoError(t, err)
	listed := mustJSON(t, e.req(t, "GET", "/v1/activities", user, nil))
	views := listed["activities"].([]any)
	require.True(t, views[0].(map[string]any)["eligible"].(bool))
	prize := views[0].(map[string]any)["prizes"].([]any)[0].(map[string]any)
	require.Equal(t, "Library item", prize["name"])
	require.Equal(t, "prize-cover", prize["cover_asset"])
	require.EqualValues(t, item, prize["item_id"])
	require.EqualValues(t, 3, prize["stock"])
	joined := mustJSON(t, e.req(t, "POST", path, user, nil))
	require.True(t, joined["joined"].(bool))
	resp = e.req(t, "POST", path, user, nil)
	require.Equal(t, 409, resp.StatusCode)
	resp.Body.Close()
	balance, err := e.app.Store.GetPointsBalance(2)
	require.NoError(t, err)
	require.Zero(t, balance.Balance)
	a, err := e.app.Store.GetActivity(id)
	require.NoError(t, err)
	require.Equal(t, "Library item", a.Prizes[0].Name)
	require.NoError(t, e.app.DrawActivity(context.Background(), a))
	page, err := e.app.Store.Inventory(context.Background(), 2, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, page.TotalQuantity)
	require.NoError(t, e.app.RetryFulfillment(context.Background(), id))
	page, err = e.app.Store.Inventory(context.Background(), 2, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, page.TotalQuantity)
	cfg, err := e.app.SaveDailyConfig(lottery.DailyConfig{Enabled: true, Name: "Daily item", StartTime: "08:00", DurationHours: 1, ConditionMatch: lottery.MatchAll, Prizes: []lottery.PrizeSpec{{PrizeType: lottery.PrizeItem, ItemID: item, Value: 3, Stock: 1}}, Conditions: []lottery.ConditionDef{{Dimension: lottery.DimensionPointsSpend, Threshold: 1, BonusMode: lottery.BonusNone}}})
	require.NoError(t, err)
	require.Equal(t, item, cfg.Prizes[0].ItemID)
	require.Equal(t, "Library item", cfg.Prizes[0].Name)
	for _, qty := range []float64{0, 1.5, 1000001} {
		body["prizes"] = []map[string]any{{"prize_type": "item", "item_id": item, "value": qty, "stock": 1}}
		resp = e.req(t, "POST", "/v1/admin/activities", admin, body)
		require.Equal(t, 400, resp.StatusCode)
		resp.Body.Close()
	}
}
