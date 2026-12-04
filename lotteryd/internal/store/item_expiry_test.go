package store_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
)

func datedGrant(t *testing.T, st *store.Store, itemID int64, quantity int, duration int64, unit, reference string) {
	t.Helper()
	r := gameplayRule(reference, 1)
	r.Action = store.EventAction{Kind: "grant_item", ItemID: itemID, Quantity: quantity, ValidityDuration: duration, ValidityUnit: unit}
	r = saveGameplayRule(t, st, r)
	receiveGameplayEvent(t, st, gameplayEvent(reference))
	drainGameplayEvents(t, st)
	require.NoError(t, st.DisableEventRule(context.Background(), r.ID))
}

func expireBatches(t *testing.T, st *store.Store, itemID int64) {
	t.Helper()
	tx, err := st.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE user_item_batches SET expires_at=statement_timestamp()-INTERVAL '1 second' WHERE user_id=2 AND item_id=$1`, itemID)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
}

func TestItemValidityValidation(t *testing.T) {
	for _, unit := range []string{"minute", "hour", "day"} {
		r := gameplayRule("validity", 1)
		r.Action = store.EventAction{Kind: "grant_item", ItemID: 1, Quantity: 1, ValidityDuration: 2, ValidityUnit: unit}
		require.NoError(t, r.Validate())
	}
	for _, a := range []store.EventAction{
		{Kind: "grant_item", ItemID: 1, Quantity: 1, ValidityDuration: -1, ValidityUnit: "day"},
		{Kind: "grant_item", ItemID: 1, Quantity: 1, ValidityDuration: 1},
		{Kind: "grant_item", ItemID: 1, Quantity: 1, ValidityDuration: 1, ValidityUnit: "second"},
		{Kind: "grant_item", ItemID: 1, Quantity: 1, ValidityDuration: 3651, ValidityUnit: "day"},
		{Kind: "grant_points", Points: 1, ValidityDuration: 1, ValidityUnit: "day"},
		{Kind: "item_effect", ItemID: 1, Quantity: 1, ValidityDuration: 1, ValidityUnit: "day"},
	} {
		r := gameplayRule("invalid", 1)
		r.Action = a
		require.ErrorIs(t, r.Validate(), store.ErrInvalidEventRule, "%+v", a)
	}
}

func TestEventGrantFixesExpiryOnReceiptAndKeepsQueuedDuration(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id, err := st.UpsertItem("dated", "Dated", "", "", "{}")
	require.NoError(t, err)
	for _, unit := range []string{"minute", "hour", "day"} {
		r := gameplayRule("dated-"+unit, 1)
		r.Action = store.EventAction{Kind: "grant_item", ItemID: id, Quantity: 2, ValidityDuration: 2, ValidityUnit: unit}
		r = saveGameplayRule(t, st, r)
		e := gameplayEvent(unit)
		e.OccurredAt = time.Now().Add(-24 * time.Hour)
		receiveGameplayEvent(t, st, e)
		receiveGameplayEvent(t, st, e)
		r.Action.ValidityDuration = 8
		saveGameplayRule(t, st, r)
		before := time.Now()
		drainGameplayEvents(t, st)
		require.NoError(t, st.DisableEventRule(ctx, r.ID))
		page, err := st.Inventory(ctx, 2, 1, 20)
		require.NoError(t, err)
		var found bool
		for _, it := range page.Items {
			if it.ExpiresAt != nil && it.ExpiresAt.After(before.Add(2*map[string]time.Duration{"minute": time.Minute, "hour": time.Hour, "day": 24 * time.Hour}[unit]-time.Second)) && it.ExpiresAt.Before(time.Now().Add(2*map[string]time.Duration{"minute": time.Minute, "hour": time.Hour, "day": 24 * time.Hour}[unit]+time.Second)) {
				found = true
				require.Equal(t, 2, it.Quantity)
			}
		}
		require.True(t, found, unit)
	}
	page, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Len(t, page.Items, 3)
	require.EqualValues(t, 6, page.TotalQuantity)
}

func TestItemUseEarliestExpiryThenPermanentAndRollsBackShortage(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id, err := st.UpsertItem("stock", "Stock", "", "", "{}")
	require.NoError(t, err)
	require.NoError(t, st.AddUserItems(2, id, 1))
	datedGrant(t, st, id, 2, 2, "day", "later")
	datedGrant(t, st, id, 1, 1, "hour", "earlier")
	require.NoError(t, st.UseUserItem(2, id, 2, "test", "first", "", nil))
	page, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 2, page.TotalQuantity)
	for _, it := range page.Items {
		if !it.Expired {
			require.Equal(t, 1, it.Quantity)
			if it.ExpiresAt != nil {
				require.True(t, it.ExpiresAt.After(time.Now().Add(24*time.Hour)))
			}
		}
	}
	require.ErrorIs(t, st.UseUserItem(2, id, 3, "test", "shortage", "", nil), store.ErrInsufficientItem)
	after, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Equal(t, page, after)
	expireBatches(t, st, id)
	require.ErrorIs(t, st.UseUserItem(2, id, 2, "test", "expired", "", nil), store.ErrInsufficientItem)
	require.NoError(t, st.UseUserItem(2, id, 1, "test", "permanent", "", nil))
	page, err = st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Zero(t, page.TotalQuantity)
	require.Len(t, page.Items, 1)
	require.True(t, page.Items[0].Expired)
	require.Equal(t, 4, page.Items[0].Quantity)
	discard := store.InventoryDiscard{RequestID: "12345678-1234-1234-1234-123456789071", ItemID: id, Quantity: 4}
	applied, err := st.DiscardInventory(ctx, 2, discard)
	require.NoError(t, err)
	require.True(t, applied)
	applied, err = st.DiscardInventory(ctx, 2, discard)
	require.NoError(t, err)
	require.False(t, applied)
	datedGrant(t, st, id, 1, 1, "hour", "new-grant")
	page, err = st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.False(t, page.Items[0].Expired)
	expireBatches(t, st, id)
	page, err = st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 1, page.Items[0].Quantity)
	require.True(t, page.Items[0].Expired)
}

func TestCreditPrefersEligibleExpiringItemAndIsolatesPartialBatchBalances(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	large := creditRule(t, st, "permanent-large", "1", 100)
	small := creditRule(t, st, "dated-small", "0.1", 100)
	datedGrant(t, st, small, 2, 1, "hour", "credit-grant")
	creditEvent(t, st, "first-dated-credit", "first-dated-credit", "0.04")
	drainGameplayEvents(t, st)
	job, err := st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.Equal(t, small, job.ItemID)
	require.Equal(t, "0.06000000", job.RemainingCredit)
	require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
	// An even earlier newly granted batch must not inherit the previous partial balance.
	datedGrant(t, st, small, 1, 1, "minute", "earliest-credit-grant")
	creditEvent(t, st, "second-dated-credit", "second-dated-credit", "0.03")
	drainGameplayEvents(t, st)
	job, err = st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.Equal(t, small, job.ItemID)
	require.Equal(t, "0.07000000", job.RemainingCredit)
	require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
	page, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	var amounts []string
	for _, it := range page.Items {
		if it.ID == small && it.ExpiresAt != nil {
			amounts = append(amounts, *it.RemainingCredit)
		}
	}
	require.Equal(t, []string{"0.07000000", "0.06000000"}, amounts)
	// Conditions still apply after sorting by expiry.
	rules, err := st.ListEventRules(ctx)
	require.NoError(t, err)
	for _, r := range rules {
		if r.Action.Kind == "item_effect" && r.Action.ItemID == small {
			r.Conditions = []store.EventCondition{{Field: "actual_cost", Operator: "gt", Value: "1"}}
			saveGameplayRule(t, st, r)
		}
	}
	creditEvent(t, st, "condition-fallback", "condition-fallback", "0.2")
	drainGameplayEvents(t, st)
	job, err = st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.Equal(t, large, job.ItemID)
	require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
	expireBatches(t, st, small)
	for _, r := range rules {
		if r.Action.Kind == "item_effect" && r.Action.ItemID == small {
			r.Conditions = nil
			saveGameplayRule(t, st, r)
		} else if r.Action.Kind == "item_effect" && r.Action.ItemID == large {
			require.NoError(t, st.DisableEventRule(ctx, r.ID))
		}
	}
	creditEvent(t, st, "expired-fallback", "expired-fallback", "0.04")
	drainGameplayEvents(t, st)
	job, err = st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.NotNil(t, job)
	// The permanent unit keeps its full balance after the dated units expire.
	require.Equal(t, small, job.ItemID)
	require.Equal(t, "0.06000000", job.RemainingCredit)
}

func TestExpiredItemEffectCannotConsumeAndAdminDeletionKeepsBatchStockConsistent(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id, err := st.UpsertItem("dated-effect", "Effect", "", "grant_points", `{"points":7}`)
	require.NoError(t, err)
	datedGrant(t, st, id, 1, 1, "hour", "effect-grant")
	r := gameplayRule("effect", 1)
	r.EventType = "user.logged_in"
	r.Action = store.EventAction{Kind: "item_effect", ItemID: id, Quantity: 1, ConsumeItem: true}
	saveGameplayRule(t, st, r)
	e := gameplayEvent("use-dated-effect")
	e.Type = "user.logged_in"
	receiveGameplayEvent(t, st, e)
	drainGameplayEvents(t, st)
	wantGameplayPoints(t, st, 7)
	datedGrant(t, st, id, 2, 1, "hour", "expired-effect-grant")
	expireBatches(t, st, id)
	e.ID = "expired-dated-effect"
	receiveGameplayEvent(t, st, e)
	drainGameplayEvents(t, st)
	wantGameplayPoints(t, st, 7)
	datedGrant(t, st, id, 2, 1, "hour", "delete-dated-grant")
	require.NoError(t, st.AddUserItems(2, id, 1))
	_, err = st.ChangeInventory(ctx, 2, 2, store.InventoryChange{RequestID: "12345678-1234-1234-1234-123456789072", ItemID: id, Quantity: 2, Operation: "delete"})
	require.NoError(t, err)
	page, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, page.TotalQuantity)
	for _, it := range page.Items {
		if !it.Expired {
			require.Nil(t, it.ExpiresAt)
		}
	}
}

func TestConcurrentDatedItemConsumptionCannotSpendExpiredOrDuplicateStock(t *testing.T) {
	st := storetest.Open(t)
	id, err := st.UpsertItem("concurrent-dated", "Concurrent", "", "", "{}")
	require.NoError(t, err)
	datedGrant(t, st, id, 1, 1, "hour", "concurrent-grant")
	var wg sync.WaitGroup
	results := make(chan error, 6)
	for i := range 6 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results <- st.UseUserItem(2, id, 1, "test", fmt.Sprint(i), "", nil)
		}(i)
	}
	wg.Wait()
	close(results)
	var success int
	for err := range results {
		if err == nil {
			success++
		} else {
			require.ErrorIs(t, err, store.ErrInsufficientItem)
		}
	}
	require.Equal(t, 1, success)
	page, err := st.Inventory(context.Background(), 2, 1, 20)
	require.NoError(t, err)
	require.Zero(t, page.TotalQuantity)
	require.Equal(t, 1, page.Items[0].Quantity)
}

func TestInventoryDeletionTargetsSelectedBatchAndDeduplicatesItsIdentity(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id, err := st.UpsertItem("delete-batch", "Delete batch", "", "", "{}")
	require.NoError(t, err)
	datedGrant(t, st, id, 1, 1, "hour", "delete-first")
	datedGrant(t, st, id, 1, 1, "day", "delete-second")
	page, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Len(t, page.Items, 2)
	batchID := page.Items[1].BatchID
	c := store.InventoryChange{RequestID: "12345678-1234-1234-1234-123456789073", ItemID: id, Quantity: 1, Operation: "delete", BatchID: &batchID}
	applied, err := st.ChangeInventory(ctx, 2, 2, c)
	require.NoError(t, err)
	require.True(t, applied)
	applied, err = st.ChangeInventory(ctx, 2, 2, c)
	require.NoError(t, err)
	require.False(t, applied)
	otherBatch := page.Items[0].BatchID
	c.BatchID = &otherBatch
	_, err = st.ChangeInventory(ctx, 2, 2, c)
	require.ErrorIs(t, err, store.ErrInventoryConflict)
	after, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Len(t, after.Items, 1)
	require.Equal(t, otherBatch, after.Items[0].BatchID)
}
