package store_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
)

func airdropStock(t *testing.T, st *store.Store, id int64) store.AirdropStockSummary {
	t.Helper()
	list, err := st.ListAdminAirdrops(context.Background())
	require.NoError(t, err)
	for _, entry := range list {
		if entry.ID == id {
			return entry.StockSummary
		}
	}
	t.Fatal("airdrop not found")
	return store.AirdropStockSummary{}
}

func TestAirdropStockCountsItemUnitsAndCommittedClaimsOnce(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	c, run := weightedAirdrop(t, st, func(c *lottery.AirdropConfig) {
		c.MaxParticipants = 1
		c.MaxWinsPerUser = 3
		c.Prizes[0].Value = 3
		c.Prizes[0].Stock = 2
	})
	summary := airdropStock(t, st, c.ID)
	list, err := st.ListAdminAirdrops(ctx)
	require.NoError(t, err)
	require.Equal(t, "active", list[0].Status)
	require.EqualValues(t, 6, *summary.Total)
	require.EqualValues(t, 6, *summary.Remaining)
	receipt, err := st.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "first")
	require.NoError(t, err)
	require.True(t, receipt.Won)
	summary = airdropStock(t, st, c.ID)
	require.EqualValues(t, 3, *summary.Remaining)
	require.Len(t, summary.Prizes, 1)
	require.EqualValues(t, 2, summary.Prizes[0].Stock)
	require.EqualValues(t, 1, summary.Prizes[0].RemainingStock)
	require.EqualValues(t, 3, summary.Awarded)
	_, err = st.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "first")
	require.NoError(t, err)
	require.Equal(t, summary, airdropStock(t, st, c.ID))
	// Editing the saved configuration cannot replace the current run's stock snapshot.
	c.Prizes[0].Value = 7
	c.Prizes[0].Stock = 10
	_, err = st.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	require.Equal(t, summary, airdropStock(t, st, c.ID))
	_, err = st.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "second")
	require.NoError(t, err)
	summary = airdropStock(t, st, c.ID)
	require.EqualValues(t, 6, *summary.Total)
	require.Zero(t, *summary.Remaining)
	require.EqualValues(t, 6, summary.Awarded)
	list, err = st.ListAdminAirdrops(ctx)
	require.NoError(t, err)
	require.Equal(t, "active", list[0].Status)
}

func TestPublicAirdropPoolUsesRunSnapshotAndCommittedAwards(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	c, run := weightedAirdrop(t, st, func(c *lottery.AirdropConfig) {
		c.DrawMode = "probability"
		c.MaxWinsPerUser = 5
		c.Prizes[0].Probability, c.Prizes[0].Value, c.Prizes[0].Stock = 1000000, 3, 2
	})
	setItemSQL(t, st, c.Prizes[0].ItemID, `UPDATE items SET cover_asset='pool-cover',description='Prize details',use_mode='active',requires_event=false,usage_scope='{"models":["test-model"]}' WHERE id=$1`)
	read := func() store.AirdropPoolPrize {
		runs, err := st.ActiveAirdrops(ctx, 2)
		require.NoError(t, err)
		require.Len(t, runs, 1)
		require.Len(t, runs[0].PrizePool, 1)
		return runs[0].PrizePool[0]
	}
	pool := read()
	require.EqualValues(t, 3, pool.Quantity)
	require.EqualValues(t, 6, *pool.TotalQuantity)
	require.EqualValues(t, 6, *pool.RemainingQuantity)
	require.Equal(t, "pool-cover", pool.CoverAsset)
	require.Equal(t, "Prize details", pool.Description)
	require.Equal(t, "active", pool.UseMode)
	require.False(t, pool.RequiresEvent)
	require.NotNil(t, pool.Effect)
	require.Equal(t, "grant_points", pool.Effect.Kind)
	require.Equal(t, []string{"test-model"}, pool.UsageScope.Models)
	_, err := st.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "award")
	require.NoError(t, err)
	_, err = st.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "award")
	require.NoError(t, err)
	c.Prizes[0].Value, c.Prizes[0].Stock = 1, 999
	_, err = st.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	pool = read()
	require.EqualValues(t, 6, *pool.TotalQuantity)
	require.EqualValues(t, 3, *pool.RemainingQuantity)
	// Another user's win consumes this shared pool, while an empty search does not.
	_, err = st.ClaimAirdropAttempt(ctx, 3, run, nil, nil, "other-user")
	require.NoError(t, err)
	miss, err := st.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "empty")
	require.NoError(t, err)
	require.False(t, miss.Won)
	pool = read()
	require.Zero(t, *pool.RemainingQuantity)
	raw, err := json.Marshal(pool)
	require.NoError(t, err)
	var public map[string]any
	require.NoError(t, json.Unmarshal(raw, &public))
	require.Len(t, public, 11)
	require.NotContains(t, public, "probability")
	require.NotContains(t, public, "repeat_win_decay_percent")
	require.NotContains(t, public, "params_json")
}

func TestPublicAirdropPoolKeepsLegacyQuantityUnlimited(t *testing.T) {
	st := storetest.Open(t)
	_, run := testAirdrop(t, st, 1000000)
	makeAirdropActive(t, st, run)
	runs, err := st.ActiveAirdrops(context.Background(), 2)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	require.Len(t, runs[0].PrizePool, 1)
	require.EqualValues(t, 2, runs[0].PrizePool[0].Quantity)
	require.Nil(t, runs[0].PrizePool[0].TotalQuantity)
	require.Nil(t, runs[0].PrizePool[0].RemainingQuantity)
}

func TestAirdropStockShowsNewPoolsBeforeSchedulingAndUnlimitedLegacyPools(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	a, err := st.UpsertItem("stock-a", "A", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	b, err := st.UpsertItem("stock-b", "B", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	c, err := st.SaveAirdrop(ctx, lottery.AirdropConfig{Name: "Future pool", Mode: "daily", StartTime: "09:00", EndTime: "18:00", StaySeconds: 60, Prizes: []lottery.AirdropPrize{
		{ItemID: a, PrizeType: "item", Value: 3, Stock: 2}, {ItemID: b, PrizeType: "item", Value: 2, Stock: 5},
	}})
	require.NoError(t, err)
	summary := airdropStock(t, st, c.ID)
	require.EqualValues(t, 16, *summary.Total)
	require.EqualValues(t, 16, *summary.Remaining)
	require.Zero(t, summary.Awarded)
	c.ID = 0
	c.Name = "Legacy pool"
	c.Prizes = []lottery.AirdropPrize{{ItemID: a, Quantity: 2, Probability: 1000000}}
	c, err = st.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	summary = airdropStock(t, st, c.ID)
	require.Nil(t, summary.Total)
	require.Nil(t, summary.Remaining)
}

func TestAirdropStockDoesNotDeductOtherDailyRuns(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	c, _ := weightedAirdrop(t, st, func(c *lottery.AirdropConfig) { c.Mode = "daily"; c.Prizes[0].Value = 2; c.Prizes[0].Stock = 3 })
	tx, err := st.Begin()
	require.NoError(t, err)
	var previous int64
	raw, err := json.Marshal(c)
	require.NoError(t, err)
	yesterday := time.Now().In(lottery.Beijing()).AddDate(0, 0, -1)
	start, end := c.Window(yesterday)
	require.NoError(t, tx.QueryRow(`INSERT INTO airdrop_runs(config_id,day,starts_at,ends_at,snapshot) VALUES($1,$2,$3,$4,$5) RETURNING id`, c.ID, yesterday.Format("2006-01-02"), start, end, raw).Scan(&previous))
	_, err = tx.Exec(`INSERT INTO airdrop_claims(run_id,user_id,result) VALUES($1,2,'{"won":true,"prize_index":0,"quantity":2}')`, previous)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	summary := airdropStock(t, st, c.ID)
	require.EqualValues(t, 6, *summary.Total)
	require.EqualValues(t, 6, *summary.Remaining)
	require.Zero(t, summary.Awarded)
	runs, err := st.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	require.EqualValues(t, 6, *runs[0].PrizePool[0].RemainingQuantity)
	require.NoError(t, st.DeleteAirdrop(ctx, c.ID))
	list, err := st.ListAdminAirdrops(ctx)
	require.NoError(t, err)
	require.Empty(t, list)
}

func TestAirdropClaimStoresWonItemArtworkWithoutInventoryLookup(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	c, run := weightedAirdrop(t, st, func(c *lottery.AirdropConfig) { c.MaxParticipants = 1 })
	itemID := c.Prizes[0].ItemID
	setItemSQL(t, st, itemID, `UPDATE items SET general_animation_asset='general-before',animation_asset='effect-only',cover_asset='cover-before' WHERE id=$1`)
	receipt, err := st.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "snapshot")
	require.NoError(t, err)
	require.NotNil(t, receipt.Item)
	require.Equal(t, "general-before", receipt.Item.GeneralAnimationAsset)
	require.Equal(t, "cover-before", receipt.Item.CoverAsset)
	require.Equal(t, receipt.GrantID, receipt.Item.ID)
	setItemSQL(t, st, itemID, `UPDATE user_items SET quantity=0 WHERE user_id=2 AND item_id=$1`)
	setItemSQL(t, st, itemID, `UPDATE items SET general_animation_asset='general-after',cover_asset='cover-after' WHERE id=$1`)
	page, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Zero(t, page.TotalQuantity)
	for range 2 {
		replay, err := st.AirdropReceipt(ctx, 2, run, "snapshot")
		require.NoError(t, err)
		require.Equal(t, "general-before", replay.Item.GeneralAnimationAsset)
		require.Equal(t, "cover-before", replay.Item.CoverAsset)
	}
	// Previously saved receipts can recover artwork from their own grant record.
	tx, err := st.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_claims SET result=result-'item' WHERE run_id=$1`, run)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	legacy, err := st.AirdropReceipt(ctx, 2, run, "snapshot")
	require.NoError(t, err)
	require.Equal(t, "general-after", legacy.Item.GeneralAnimationAsset)
}
