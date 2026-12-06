package store_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
)

func TestImmediateBalanceNeedsNoRuleAndKeepsJobAndAnimationIdempotent(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id, err := st.UpsertItem("immediate-balance", "Balance", "", "grant_balance", `{"amount":"0.12345678"}`)
	require.NoError(t, err)
	configureUseAnimation(t, st, id)
	setItemSQL(t, st, id, `UPDATE items SET use_mode='active',requires_event=false,usage_scope='{"long_context_only":true,"models":["unused"]}' WHERE id=$1`)
	require.NoError(t, st.AddUserItems(2, id, 2))
	request := store.InventoryActivation{RequestID: "12345678-1234-1234-1234-123456789001", ItemID: id}
	var wg sync.WaitGroup
	results := make(chan bool, 6)
	errs := make(chan error, 6)
	for range 6 {
		wg.Go(func() { applied, err := st.ActivateInventory(ctx, 2, request); results <- applied; errs <- err })
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	n := 0
	for applied := range results {
		if applied {
			n++
		}
	}
	require.Equal(t, 1, n)
	require.EqualValues(t, 1, gameplayInventory(t, st, id))
	page, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.False(t, page.Items[0].Using)
	require.False(t, page.Items[0].RequiresEvent)
	receipts, err := st.RecentItemEffects(ctx, 2)
	require.NoError(t, err)
	require.Empty(t, receipts)
	setItemSQL(t, st, id, `UPDATE items SET params_json='{"amount":"9"}' WHERE id=$1`)
	job, err := st.NextItemBalance(ctx)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.Equal(t, "0.12345678", job.Amount)
	require.NoError(t, st.FinishItemBalance(ctx, job.EffectID, errors.New("offline")))
	setItemSQL(t, st, id, `UPDATE item_balance_jobs SET available_at=NOW() WHERE (payload->>'item_id')::bigint=$1`)
	retry, err := st.NextItemBalance(ctx)
	require.NoError(t, err)
	require.Equal(t, job, retry)
	require.NoError(t, st.FinishItemBalance(ctx, job.EffectID, nil))
	require.NoError(t, st.FinishItemBalance(ctx, job.EffectID, nil))
	receipts, err = st.RecentItemEffects(ctx, 2)
	require.NoError(t, err)
	require.Len(t, receipts, 1)
	require.Equal(t, "0.12345678", receipts[0].Value)
	// An ordinary event cannot also use the remaining no-event item.
	setItemSQL(t, st, id, `UPDATE items SET usage_scope='{}' WHERE id=$1`)
	rule := gameplayRule("no event double-use", 0)
	rule.Action = store.EventAction{Kind: "item_effect", ItemID: id, Quantity: 1, ConsumeItem: true}
	saveGameplayRule(t, st, rule)
	receiveGameplayEvent(t, st, gameplayEvent("ignore-no-event-item"))
	drainGameplayEvents(t, st)
	require.EqualValues(t, 1, gameplayInventory(t, st, id))
	job, err = st.NextItemBalance(ctx)
	require.NoError(t, err)
	require.Nil(t, job)
	request.RequestID = "12345678-1234-1234-1234-123456789002"
	applied, err := st.ActivateInventory(ctx, 2, request)
	require.NoError(t, err)
	require.True(t, applied)
	job, err = st.NextItemBalance(ctx)
	require.NoError(t, err)
	require.Equal(t, "9", job.Amount)
}

func TestRequiresEventDefaultAndOmittedUpdatePreserveExistingBehavior(t *testing.T) {
	st := storetest.Open(t)
	asset := "direct-config-art"
	require.NoError(t, st.SavePointsAsset(store.PointsAsset{ID: asset, Kind: "svg", MIME: "image/svg+xml", Data: []byte(`<svg/>`)}, 2))
	it := store.ManagedItem{Code: "event-config", Name: "Balance", CoverAsset: asset, ActiveAsset: asset, ExpiredAsset: asset, AnimationAsset: asset, UseMode: "active", Effect: &store.EventAction{Kind: "grant_balance", Amount: "1"}}
	saved, err := st.SaveManagedItem(it)
	require.NoError(t, err)
	require.True(t, *saved.RequiresEvent)
	require.NoError(t, st.AddUserItems(2, saved.ID, 2))
	applied, err := st.ActivateInventory(context.Background(), 2, store.InventoryActivation{RequestID: "12345678-1234-1234-1234-123456789001", ItemID: saved.ID})
	require.NoError(t, err)
	require.True(t, applied)
	job, err := st.NextItemBalance(context.Background())
	require.NoError(t, err)
	require.Nil(t, job)
	require.EqualValues(t, 2, gameplayInventory(t, st, saved.ID))
	noEvent := false
	saved.RequiresEvent = &noEvent
	saved, err = st.SaveManagedItem(saved)
	require.NoError(t, err)
	page, err := st.Inventory(context.Background(), 2, 1, 20)
	require.NoError(t, err)
	require.False(t, page.Items[0].Using)
	saved.RequiresEvent = nil
	saved.Name = "Renamed"
	_, err = st.SaveManagedItem(saved)
	require.NoError(t, err)
	list, err := st.ListManagedItems()
	require.NoError(t, err)
	require.False(t, *list[0].RequiresEvent)
	saved.UseMode = "passive"
	_, err = st.SaveManagedItem(saved)
	require.ErrorIs(t, err, store.ErrInvalidShopData)
	saved.UseMode = "active"
	saved.Effect = &store.EventAction{Kind: "usage_credit"}
	saved.Effect.Credit = "1"
	saved.Effect.MinPercent = 100
	saved.Effect.ExhaustPercent = 10
	_, err = st.SaveManagedItem(saved)
	require.ErrorIs(t, err, store.ErrInvalidShopData)
}

func TestImmediateUseHonorsBatchExpiryScheduleAndRollsBackFailedReward(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	target, err := st.UpsertItem("direct-target", "Target", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	id, err := st.UpsertItem("direct-gift", "Gift", "", "grant_item", fmt.Sprintf(`{"item_id":%d,"quantity":2}`, target))
	require.NoError(t, err)
	setItemSQL(t, st, id, `UPDATE items SET use_mode='active',requires_event=false WHERE id=$1`)
	tx, err := st.Begin()
	require.NoError(t, err)
	var batch int64
	require.NoError(t, tx.QueryRow(`INSERT INTO user_item_batches(user_id,item_id,quantity,expires_at) VALUES(2,$1,1,$2) RETURNING id`, id, time.Now().Add(time.Hour)).Scan(&batch))
	require.NoError(t, tx.Commit())
	require.NoError(t, st.AddUserItems(2, id, 2))
	request := store.InventoryActivation{RequestID: "12345678-1234-1234-1234-123456789001", ItemID: id, BatchID: batch}
	setItemSQL(t, st, id, `UPDATE items SET usage_scope='{"time_window":{"mode":"date","start_date":"2000-01-01","start_time":"00:00","end_time":"00:00"}}' WHERE id=$1`)
	_, err = st.ActivateInventory(ctx, 2, request)
	require.ErrorIs(t, err, store.ErrInvalidShopData)
	setItemSQL(t, st, id, `UPDATE items SET usage_scope='{}' WHERE id=$1`)
	setItemSQL(t, st, target, `UPDATE items SET status='disabled' WHERE id=$1`)
	_, err = st.ActivateInventory(ctx, 2, request)
	require.Error(t, err)
	require.EqualValues(t, 2, gameplayInventory(t, st, id))
	setItemSQL(t, st, target, `UPDATE items SET status='active' WHERE id=$1`)
	applied, err := st.ActivateInventory(ctx, 2, request)
	require.NoError(t, err)
	require.True(t, applied)
	require.EqualValues(t, 1, gameplayInventory(t, st, id))
	require.EqualValues(t, 2, gameplayInventory(t, st, target))
	request.RequestID = "12345678-1234-1234-1234-123456789002"
	_, err = st.ActivateInventory(ctx, 2, request)
	require.ErrorIs(t, err, store.ErrInsufficientItem) // Selected batch is exhausted; permanent stock stays untouched.
	request.BatchID = 0
	applied, err = st.ActivateInventory(ctx, 2, request)
	require.NoError(t, err)
	require.True(t, applied)
	require.EqualValues(t, 0, gameplayInventory(t, st, id))
}
