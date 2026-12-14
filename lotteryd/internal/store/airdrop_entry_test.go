package store_test

import (
	"context"
	"fmt"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
	"sync"
	"testing"
	"time"
)

func inviteEntry(t *testing.T, s *store.Store, run int64) {
	t.Helper()
	_, _, _, err := s.InviteAirdrop(context.Background(), 2, run)
	require.NoError(t, err)
}
func TestAirdropFirstPointsThenAutomaticItemReentryAndRollback(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	ticket, err := s.UpsertItem("entry-ticket", "Entry ticket", "", "grant_points", `{"points":100}`)
	require.NoError(t, err)
	_, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {
		c.MaxWinsPerUser = 5
		c.MaxParticipants = 1
		c.Prizes[0].Stock = 5
		c.EntryCost = &lottery.AirdropEntryCost{Kind: "points", Quantity: 10}
		c.MaxSearchesPerUser = 1
		c.AllowExtraSearch = true
		c.ExtraSearchCost = &lottery.AirdropEntryCost{Kind: "item", ItemID: ticket, Quantity: 2}
	})
	_, _, err = s.GrantPoints(2, 20, "test", "test", "entry", "", nil)
	require.NoError(t, err)
	require.NoError(t, s.AddUserItems(2, ticket, 4))
	tx, err := s.Begin()
	require.NoError(t, err)
	// One expired unit must remain; consume the soonest valid unit before permanent stock.
	_, err = tx.Exec(`INSERT INTO user_item_batches(user_id,item_id,quantity,expires_at,created_at) VALUES(2,$1,1,clock_timestamp()-INTERVAL '1 hour',clock_timestamp()),(2,$1,1,clock_timestamp()+INTERVAL '1 hour',clock_timestamp())`, ticket)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	inviteEntry(t, s, run)
	entry, err := s.EnterAirdropWithUsage(ctx, 2, run, nil, "first")
	require.NoError(t, err)
	require.Equal(t, 1, entry.EntryCount)
	for _, key := range []string{"first", "alias"} {
		again, err := s.EnterAirdropWithUsage(ctx, 2, run, nil, key)
		require.NoError(t, err)
		require.True(t, again.EnteredAt.Equal(entry.EnteredAt))
	}
	balance, err := s.GetPointsBalance(2)
	require.NoError(t, err)
	require.EqualValues(t, 20, balance.Balance)
	_, err = s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "draw-first")
	require.NoError(t, err)
	require.NoError(t, s.DeclineAirdrop(ctx, 2, run))
	_, err = s.EnterAirdropWithUsage(ctx, 2, run, nil, "first")
	require.ErrorIs(t, err, store.ErrAirdropEntryEnded)
	entry, err = s.EnterAirdropWithUsage(ctx, 2, run, nil, "second")
	require.NoError(t, err)
	require.Equal(t, 2, entry.EntryCount)
	require.Equal(t, "none", entry.Cost.Kind)
	require.Equal(t, "Entry ticket", entry.NextEntryCost.ItemName)
	_, err = s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "draw-second")
	require.NoError(t, err)
	require.NoError(t, s.DeclineAirdrop(ctx, 2, run))
	_, err = s.EnterAirdropWithUsage(ctx, 2, run, nil, "shortage")
	require.NoError(t, err)
	runs, err := s.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Contains(t, runs[0].SearchBlockedReason, "道具不足")
	_, err = s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "shortage-draw")
	require.ErrorIs(t, err, store.ErrInsufficientItem)
	page, err := s.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 3, page.TotalQuantity)
	tx, err = s.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	var expired, valid, entries, usages int
	require.NoError(t, tx.QueryRow(`SELECT COALESCE(sum(quantity) FILTER(WHERE expires_at<clock_timestamp()),0),COALESCE(sum(quantity) FILTER(WHERE expires_at>clock_timestamp()),0) FROM user_item_batches WHERE user_id=2 AND item_id=$1`, ticket).Scan(&expired, &valid))
	require.Equal(t, 1, expired)
	require.Zero(t, valid)
	require.NoError(t, tx.QueryRow(`SELECT entry_count FROM airdrop_visits WHERE run_id=$1 AND user_id=2`, run).Scan(&entries))
	require.Equal(t, 3, entries)
	require.NoError(t, tx.QueryRow(`SELECT count(*) FROM item_usage_records WHERE user_id=2 AND ref_type='airdrop_search'`).Scan(&usages))
	require.Equal(t, 1, usages)
	balance, err = s.GetPointsBalance(2)
	require.NoError(t, err)
	require.EqualValues(t, 10, balance.Balance)
}
func TestAirdropConcurrentEntryRequestsAreFreeAndClosedEntryCostsNothing(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	_, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) { c.EntryCost = &lottery.AirdropEntryCost{Kind: "points", Quantity: 10} })
	_, _, err := s.GrantPoints(2, 100, "test", "test", "concurrent-entry", "", nil)
	require.NoError(t, err)
	inviteEntry(t, s, run)
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			entry, err := s.EnterAirdropWithUsage(ctx, 2, run, nil, fmt.Sprintf("entry-%d", i))
			if err != nil {
				t.Error(err)
			} else if entry.EntryCount != 1 {
				t.Errorf("entry count %d", entry.EntryCount)
			}
		}(i)
	}
	wg.Wait()
	balance, err := s.GetPointsBalance(2)
	require.NoError(t, err)
	require.EqualValues(t, 100, balance.Balance)
	require.NoError(t, s.CloseAirdrop(ctx, 2, run))
	_, err = s.EnterAirdropWithUsage(ctx, 2, run, nil, "closed")
	require.ErrorIs(t, err, store.ErrNotJoinable)
	balance, err = s.GetPointsBalance(2)
	require.NoError(t, err)
	require.EqualValues(t, 100, balance.Balance)
}
func TestAirdropLegacySpendBecomesEntryCostAndDoesNotBlockOpening(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	c, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {
		c.Conditions = []lottery.ConditionDef{{Dimension: lottery.DimensionPointsSpend, Threshold: 10, BonusMode: lottery.BonusNone}}
		c.MaxParticipants = 1
	})
	require.Empty(t, c.Conditions)
	require.EqualValues(t, 10, c.EntryCost.Quantity)
	_, _, err := s.GrantPoints(2, 10, "test", "test", "legacy-entry", "", nil)
	require.NoError(t, err)
	inviteEntry(t, s, run)
	_, err = s.EnterAirdropWithUsage(ctx, 2, run, nil, "entry")
	require.NoError(t, err)
	zero := int64(0)
	receipt, err := s.ClaimAirdropAttempt(ctx, 2, run, &lottery.UserUsage{UserID: 2, PointsBalance: &zero}, nil, "draw")
	require.NoError(t, err)
	require.True(t, receipt.Won)
	balance, err := s.GetPointsBalance(2)
	require.NoError(t, err)
	require.Zero(t, balance.Balance)
}
func TestAirdropEndedEntryCannotSpendResources(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	_, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) { c.EntryCost = &lottery.AirdropEntryCost{Kind: "points", Quantity: 10} })
	_, _, err := s.GrantPoints(2, 20, "test", "test", "ended", "", nil)
	require.NoError(t, err)
	inviteEntry(t, s, run)
	tx, err := s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_runs SET ends_at=$2 WHERE id=$1`, run, time.Now().Add(-time.Second))
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	_, err = s.EnterAirdropWithUsage(ctx, 2, run, nil, "late")
	require.ErrorIs(t, err, store.ErrNotJoinable)
	balance, err := s.GetPointsBalance(2)
	require.NoError(t, err)
	require.EqualValues(t, 20, balance.Balance)
}

func TestAirdropEmptyFirstSearchThenPaidSearchAndUnusedSearchSurvivesLeaving(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	_, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {
		c.EntryCost = &lottery.AirdropEntryCost{Kind: "none"}
		c.MaxSearchesPerUser = 1
		c.AllowExtraSearch = true
		c.ExtraSearchCost = &lottery.AirdropEntryCost{Kind: "points", Quantity: 10}
		c.Blacklist = []string{"user2@example.test"}
	})
	usage := &lottery.UserUsage{UserID: 2, Email: "user2@example.test"}
	_, _, err := s.GrantPoints(2, 10, "test", "test", "search-cost", "", nil)
	require.NoError(t, err)
	inviteEntry(t, s, run)
	first, err := s.EnterAirdropWithUsage(ctx, 2, run, usage, "first")
	require.NoError(t, err)
	require.Equal(t, "none", first.Cost.Kind)
	receipt, err := s.ClaimAirdropAttempt(ctx, 2, run, usage, nil, "empty-first")
	require.NoError(t, err)
	require.False(t, receipt.Won)
	require.Equal(t, 1, receipt.DrawCount)
	require.EqualValues(t, 10, receipt.NextEntryCost.Quantity)
	// A fresh open key cannot bypass paying for the next search.
	_, err = s.ClaimAirdropAttempt(ctx, 2, run, usage, nil, "unpaid")
	require.ErrorIs(t, err, store.ErrAirdropSearchRequired)
	second, err := s.EnterAirdropWithUsage(ctx, 2, run, usage, "continue")
	require.NoError(t, err)
	require.Equal(t, 2, second.EntryCount)
	require.Equal(t, "none", second.Cost.Kind)
	// Leaving before opening must retain this paid search, including refreshed metadata.
	require.NoError(t, s.DeclineAirdrop(ctx, 2, run))
	runs, err := s.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Equal(t, 1, runs[0].DrawCount)
	require.EqualValues(t, 10, runs[0].NextEntryCost.Quantity)
	resume, err := s.EnterAirdropWithUsage(ctx, 2, run, usage, "resume")
	require.NoError(t, err)
	require.Equal(t, 2, resume.EntryCount)
	require.Equal(t, "none", resume.Cost.Kind)
	receipt, err = s.ClaimAirdropAttempt(ctx, 2, run, usage, nil, "empty-second")
	require.NoError(t, err)
	require.False(t, receipt.Won)
	require.Equal(t, 2, receipt.DrawCount)
	for range 2 {
		replay, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "empty-second")
		require.NoError(t, err)
		require.Equal(t, receipt, replay)
	}
	_, err = s.EnterAirdropWithUsage(ctx, 2, run, usage, "no-points")
	require.NoError(t, err)
	_, err = s.ClaimAirdropAttempt(ctx, 2, run, usage, nil, "still-unpaid")
	require.ErrorIs(t, err, store.ErrInsufficientPoints)
	balance, err := s.GetPointsBalance(2)
	require.NoError(t, err)
	require.Zero(t, balance.Balance)
}

func TestAirdropSearchLimitFreeViewingAndExtraSearchCosts(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	c, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {
		c.DrawMode = "probability"
		c.Prizes[0].Probability = 1000000
		c.Prizes[0].Stock = 10
		c.MaxSearchesPerUser = 2
	})
	inviteEntry(t, s, run)
	for i := range 2 {
		_, err := s.EnterAirdropWithUsage(ctx, 2, run, nil, fmt.Sprintf("search-%d", i))
		require.NoError(t, err)
		receipt, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, fmt.Sprintf("draw-%d", i))
		require.NoError(t, err)
		require.Equal(t, i+1, receipt.DrawCount)
		require.Equal(t, i == 0, receipt.Won)
		require.Equal(t, 1, receipt.Wins)
	}
	// Both the win and the empty box count; entering remains free and possible.
	require.NoError(t, s.DeclineAirdrop(ctx, 2, run))
	view, err := s.EnterAirdropWithUsage(ctx, 2, run, nil, "view")
	require.NoError(t, err)
	require.Equal(t, 2, view.EntryCount)
	require.Equal(t, "none", view.Cost.Kind)
	require.NoError(t, s.RequireAirdropEntry(ctx, 2, run))
	_, err = s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "blocked")
	require.ErrorIs(t, err, store.ErrAirdropSearchLimit)
	before := airdropStock(t, s, c.ID)
	c.AllowExtraSearch = true
	c.ExtraSearchCost = &lottery.AirdropEntryCost{Kind: "points", Quantity: 10}
	_, err = s.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	require.Equal(t, before, airdropStock(t, s, c.ID))
	runs, err := s.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	require.True(t, runs[0].AllowExtraSearch)
	require.Equal(t, 2, runs[0].MaxSearchesPerUser)
	require.EqualValues(t, 10, runs[0].NextEntryCost.Quantity)
	_, _, err = s.GrantPoints(2, 10, "test", "test", "extra-search", "", nil)
	require.NoError(t, err)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.EnterAirdropWithUsage(ctx, 2, run, nil, fmt.Sprintf("extra-%d", i))
			if err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	receipt, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "extra-draw")
	require.NoError(t, err)
	require.False(t, receipt.Won)
	require.Equal(t, 3, receipt.DrawCount)
	_, err = s.EnterAirdropWithUsage(ctx, 2, run, nil, "insufficient")
	require.NoError(t, err)
	_, err = s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "insufficient-draw")
	require.ErrorIs(t, err, store.ErrInsufficientPoints)
	replayed, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "extra-draw")
	require.NoError(t, err)
	require.Equal(t, receipt, replayed)
	balance, err := s.GetPointsBalance(2)
	require.NoError(t, err)
	require.Zero(t, balance.Balance)
	// Changing extra searches to free takes effect in this run without resetting counts.
	c.ExtraSearchCost = &lottery.AirdropEntryCost{Kind: "none"}
	_, err = s.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	entry, err := s.EnterAirdropWithUsage(ctx, 2, run, nil, "free-extra")
	require.NoError(t, err)
	require.Equal(t, "none", entry.Cost.Kind)
	receipt, err = s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "free-extra-draw")
	require.NoError(t, err)
	require.Equal(t, 4, receipt.DrawCount)
	require.False(t, receipt.Won)
	// Disabling extra searches restores the button limit, while viewing stays available.
	c.AllowExtraSearch = false
	_, err = s.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	_, err = s.EnterAirdropWithUsage(ctx, 2, run, nil, "view-again")
	require.NoError(t, err)
	_, err = s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "blocked-again")
	require.ErrorIs(t, err, store.ErrAirdropSearchLimit)
	runs, err = s.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Equal(t, 4, runs[0].DrawCount)
	require.Equal(t, 1, runs[0].Wins)
}

func TestAirdropSearchChargesAtomicallyAndReportsResources(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	c, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {
		c.EntryCost = &lottery.AirdropEntryCost{Kind: "points", Quantity: 10}
		c.MaxWinsPerUser = 10
	})
	inviteEntry(t, s, run)
	entry, err := s.EnterAirdropWithUsage(ctx, 2, run, nil, "no-funds")
	require.NoError(t, err)
	require.Equal(t, "none", entry.Cost.Kind)
	require.Contains(t, entry.SearchBlockedReason, "积分不足")
	_, err = s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "open")
	require.ErrorIs(t, err, store.ErrInsufficientPoints)
	_, _, err = s.GrantPoints(2, 20, "test", "test", "funds", "", nil)
	require.NoError(t, err)
	runs, err := s.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Empty(t, runs[0].SearchBlockedReason)
	// An invalid reward must roll back a charge made earlier in this transaction.
	tx, err := s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE items SET status='inactive' WHERE id=$1`, c.Prizes[0].ItemID)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	_, err = s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "open")
	require.ErrorIs(t, err, store.ErrInvalidShopData)
	balance, err := s.GetPointsBalance(2)
	require.NoError(t, err)
	require.EqualValues(t, 20, balance.Balance)
	tx, err = s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE items SET status='active' WHERE id=$1`, c.Prizes[0].ItemID)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "open")
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	balance, err = s.GetPointsBalance(2)
	require.NoError(t, err)
	require.EqualValues(t, 10, balance.Balance)
	_, err = s.EnterAirdropWithUsage(ctx, 2, run, nil, "next")
	require.NoError(t, err)
	claim, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "next-open")
	require.NoError(t, err)
	require.Contains(t, claim.SearchBlockedReason, "积分不足")
	// A stale client cannot overdraw even if it ignores the disabled button.
	_, err = s.EnterAirdropWithUsage(ctx, 2, run, nil, "view-only")
	require.NoError(t, err)
	_, err = s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "too-much")
	require.ErrorIs(t, err, store.ErrInsufficientPoints)
}

func TestAirdropPreviouslyPaidSearchIsNotChargedAgain(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	_, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) { c.EntryCost = &lottery.AirdropEntryCost{Kind: "points", Quantity: 10} })
	inviteEntry(t, s, run)
	_, err := s.EnterAirdropWithUsage(ctx, 2, run, nil, "old-paid")
	require.NoError(t, err)
	tx, err := s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_entries SET cost='{"kind":"points","quantity":10}' WHERE run_id=$1 AND user_id=2`, run)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	runs, err := s.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Empty(t, runs[0].SearchBlockedReason)
	require.Equal(t, "none", runs[0].NextEntryCost.Kind)
	_, err = s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "old-open")
	require.NoError(t, err)
	balance, err := s.GetPointsBalance(2)
	require.NoError(t, err)
	require.Zero(t, balance.Balance)
}

func TestEmberEntryCost(t *testing.T) {
	for _, kind := range []string{"points", "item"} {
		t.Run(kind, func(t *testing.T) {
			s := storetest.Open(t)
			ctx := t.Context()
			c, id := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {
				c.Effect = "ember-echo"
				c.Prizes = nil
				c.Rewards = &lottery.EmberRewards{Budget: 2, Ranges: []lottery.EmberRange{{Min: 1, Max: 1, Probability: 100}}}
			})
			runs, err := s.ActiveAirdrops(ctx, 2)
			require.NoError(t, err)
			old := runs[0].EmberVersion
			cost := &lottery.AirdropEntryCost{Kind: kind, Quantity: 2}
			if kind == "item" {
				cost.ItemID, err = s.UpsertItem("ember-key", "星钥", "", "grant_points", `{"points":100}`)
				require.NoError(t, err)
				require.NoError(t, s.AddUserItems(2, cost.ItemID, 1))
			}
			c.EntryCost = cost
			_, err = s.SaveAirdrop(ctx, c)
			require.NoError(t, err)
			runs, err = s.ActiveAirdrops(ctx, 2)
			require.NoError(t, err)
			require.Contains(t, runs[0].SearchBlockedReason, "开启需要")
			version := runs[0].EmberVersion
			_, err = s.OpenEmber(ctx, 2, id, nil, version)
			require.Error(t, err)
			if kind == "points" {
				_, _, err = s.GrantPoints(2, 3, "test", "test", "initial", "", nil)
				require.NoError(t, err)
			} else {
				require.NoError(t, s.AddUserItems(2, cost.ItemID, 2))
			}
			for _, v := range []string{"", old} {
				_, err = s.OpenEmber(ctx, 2, id, nil, v)
				require.ErrorIs(t, err, store.ErrEmberChanged)
			}
			for range 2 {
				receipt, err := s.OpenEmber(ctx, 2, id, nil, version)
				require.NoError(t, err)
				require.EqualValues(t, 100, receipt.AmountCents)
			}
			if kind == "points" {
				b, err := s.GetPointsBalance(2)
				require.NoError(t, err)
				require.EqualValues(t, 1, b.Balance)
			} else {
				page, err := s.Inventory(ctx, 2, 1, 20)
				require.NoError(t, err)
				require.EqualValues(t, 1, page.TotalQuantity)
				tx, err := s.Begin()
				require.NoError(t, err)
				defer tx.Rollback()
				var n int
				require.NoError(t, tx.QueryRow(`SELECT count(*) FROM item_usage_records WHERE user_id=2 AND ref_type='ember_open' AND quantity=2`).Scan(&n))
				require.Equal(t, 1, n)
			}
		})
	}
}
