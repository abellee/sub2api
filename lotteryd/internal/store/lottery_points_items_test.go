package store_test

import (
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
	"sync"
	"testing"
	"time"
)

func pointsLottery(t *testing.T, s *store.Store, name string, cost float64) int64 {
	t.Helper()
	a := &lottery.Activity{Name: name, StartsAt: time.Now().Add(-time.Hour), DrawsAt: time.Now().Add(time.Hour), ConditionMatch: lottery.MatchAll, Prizes: []lottery.Prize{{Name: "Balance", PrizeType: lottery.PrizeBalance, Value: 1, Stock: 1}}}
	if cost > 0 {
		a.Conditions = []lottery.ConditionDef{{Dimension: lottery.DimensionPointsSpend, Threshold: cost, BonusMode: lottery.BonusNone}}
	}
	id, err := s.CreateActivity(a)
	require.NoError(t, err)
	return id
}

func TestLotteryParticipationChargesAtomicallyOnceAndCannotOverspendAcrossActivities(t *testing.T) {
	s := storetest.Open(t)
	_, _, err := s.GrantPoints(2, 15, "test", "test", "seed", "", nil)
	require.NoError(t, err)
	id := pointsLottery(t, s, "first", 10)
	require.NoError(t, s.AddParticipant(id, 2, "user2@test.local", 1, 0))
	require.ErrorIs(t, s.AddParticipant(id, 2, "user2@test.local", 1, 0), store.ErrAlreadyJoined)
	b, err := s.GetPointsBalance(2)
	require.NoError(t, err)
	require.EqualValues(t, 5, b.Balance)
	require.EqualValues(t, 10, b.TotalSpent)
	second := pointsLottery(t, s, "second", 10)
	require.ErrorIs(t, s.AddParticipant(second, 2, "user2@test.local", 1, 0), store.ErrInsufficientPoints)
	joined, err := s.HasParticipant(second, 2)
	require.NoError(t, err)
	require.False(t, joined)
	_, _, err = s.GrantPoints(2, 5, "test", "test", "topup", "", nil)
	require.NoError(t, err)
	third := pointsLottery(t, s, "third", 10)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, activity := range []int64{second, third} {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- s.AddParticipant(activity, 2, "user2@test.local", 1, 0) }()
	}
	wg.Wait()
	close(errs)
	success := 0
	for err := range errs {
		if err == nil {
			success++
		} else {
			require.ErrorIs(t, err, store.ErrInsufficientPoints)
		}
	}
	require.Equal(t, 1, success)
	b, err = s.GetPointsBalance(2)
	require.NoError(t, err)
	require.Zero(t, b.Balance)
}

func TestLotteryParticipationFailureRollsBackPoints(t *testing.T) {
	s := storetest.Open(t)
	_, _, err := s.GrantPoints(2, 20, "test", "test", "seed", "", nil)
	require.NoError(t, err)
	id := pointsLottery(t, s, "closed", 10)
	require.NoError(t, s.SetActivityStatus(id, "archived"))
	require.Error(t, s.AddParticipant(id, 2, "user2@test.local", 1, 0))
	b, err := s.GetPointsBalance(2)
	require.NoError(t, err)
	require.EqualValues(t, 20, b.Balance)
}

func TestLotteryItemPrizeUsesLibraryNameAndGrantsOnceWithReceipt(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	item, err := s.UpsertItem("lottery-shield", "Library shield", "", "grant_points", `{"points":2}`)
	require.NoError(t, err)
	a := &lottery.Activity{Name: "item lottery", StartsAt: time.Now().Add(-time.Hour), DrawsAt: time.Now().Add(time.Hour), ConditionMatch: lottery.MatchAll, Prizes: []lottery.Prize{{Name: "untrusted name", PrizeType: lottery.PrizeItem, ItemID: item, Value: 3, Stock: 1}}}
	id, err := s.CreateActivity(a)
	require.NoError(t, err)
	saved, err := s.GetActivity(id)
	require.NoError(t, err)
	require.Equal(t, "Library shield", saved.Prizes[0].Name)
	require.NoError(t, s.AddParticipant(id, 2, "user2@test.local", 1, 0))
	_, err = s.DrawActivity(id)
	require.NoError(t, err)
	wins, err := s.ListWinnersByActivity(id)
	require.NoError(t, err)
	require.Len(t, wins, 1)
	require.Equal(t, item, wins[0].ItemID)
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- s.FulfillLotteryItem(ctx, wins[0].ID) }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	// A late failure from a concurrent worker must not reopen an already granted prize.
	require.NoError(t, s.UpdateWinnerFulfillment(wins[0].ID, lottery.FulfillmentFailed, "", "", "late failure"))
	require.NoError(t, s.FulfillLotteryItem(ctx, wins[0].ID))
	page, err := s.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 3, page.TotalQuantity)
	grants, err := s.RecentItemGrants(ctx, 2)
	require.NoError(t, err)
	require.Len(t, grants, 1)
	require.Equal(t, 3, grants[0].Quantity)
	wins, err = s.ListWinnersByUser(2)
	require.NoError(t, err)
	require.Equal(t, "done", wins[0].Fulfillment)
	require.Equal(t, grants[0].ID, wins[0].GrantID)
	// An unavailable item is rejected before a new activity can be saved.
	tx, err := s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE items SET status='disabled' WHERE id=$1`, item)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	_, err = s.CreateActivity(a)
	require.True(t, errors.Is(err, store.ErrInvalidShopData))
}

func TestLotteryPoolRetainsItemCoverAndGrantsOnePerWinner(t *testing.T) {
	s, _ := cachedStore(t)
	ctx := context.Background()
	item, err := s.UpsertItem("pool-shield", "Library shield", "", "grant_points", `{"points":2}`)
	require.NoError(t, err)
	tx, err := s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE items SET cover_asset='shield-cover' WHERE id=$1`, item)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	a := &lottery.Activity{Name: "Pool", StartsAt: time.Now().Add(-time.Hour), DrawsAt: time.Now().Add(time.Hour), ConditionMatch: lottery.MatchAll, Prizes: []lottery.Prize{{Name: "untrusted", PrizeType: lottery.PrizeItem, ItemID: item, Value: 1, Stock: 3, Weight: 2}}}
	id, err := s.CreateActivity(a)
	require.NoError(t, err)
	// Exercise the cached activity list as well as the separate detail query.
	for range 2 {
		list, err := s.ListActivities()
		require.NoError(t, err)
		require.Len(t, list, 1)
		p := list[0].Prizes[0]
		require.Equal(t, item, p.ItemID)
		require.Equal(t, "Library shield", p.Name)
		require.Equal(t, "shield-cover", p.CoverAsset)
		require.EqualValues(t, 3, p.Stock)
	}
	detail, err := s.GetActivity(id)
	require.NoError(t, err)
	require.Equal(t, "shield-cover", detail.Prizes[0].CoverAsset)
	require.NoError(t, s.AddParticipant(id, 2, "user2@test.local", 1, 0))
	_, err = s.DrawActivity(id)
	require.NoError(t, err)
	wins, err := s.ListWinnersByActivity(id)
	require.NoError(t, err)
	require.Len(t, wins, 1)
	require.EqualValues(t, 1, wins[0].Value)
	require.NoError(t, s.FulfillLotteryItem(ctx, wins[0].ID))
	page, err := s.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, page.TotalQuantity)
}
