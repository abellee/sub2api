package store_test

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
	"sync"
	"testing"
	"time"
)

func insertAnimationReceipt(st *store.Store, id string, uid int64, at *time.Time) error {
	tx, err := st.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	payload, err := json.Marshal(store.ItemEffectReceipt{ID: id, UserID: uid, ItemID: int64(len(id) + 7), AnimationAsset: "effect", Target: "bottom_right"})
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO item_effect_receipts(id,user_id,payload,completed_at) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, id, uid, payload, at)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func TestAnimationIntervalIsPerUserAndSuppressedReceiptsNeverReplay(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	require.NoError(t, st.SaveItemAnimationSettings(ctx, store.ItemAnimationSettings{IntervalSeconds: 30}))
	settings, err := st.ItemAnimationSettings(ctx)
	require.NoError(t, err)
	require.Equal(t, 30, settings.IntervalSeconds)
	base := time.Now().Add(-time.Minute)
	for _, x := range []struct {
		id     string
		uid    int64
		offset time.Duration
	}{{"first", 2, 0}, {"suppressed", 2, time.Second}, {"another-user", 3, time.Second}, {"next", 2, 31 * time.Second}} {
		at := base.Add(x.offset)
		require.NoError(t, insertAnimationReceipt(st, x.id, x.uid, &at))
	}
	for range 2 {
		receipts, err := st.RecentItemEffects(ctx, 2)
		require.NoError(t, err)
		require.Len(t, receipts, 2)
		require.Equal(t, "first", receipts[0].ID)
		require.Equal(t, "next", receipts[1].ID)
	}
	other, err := st.RecentItemEffects(ctx, 3)
	require.NoError(t, err)
	require.Len(t, other, 1)
	// A notification decision never deletes the underlying successful effect receipt.
	tx, err := st.Begin()
	require.NoError(t, err)
	var total int
	require.NoError(t, tx.QueryRow(`SELECT count(*) FROM item_effect_receipts`).Scan(&total))
	require.NoError(t, tx.Rollback())
	require.Equal(t, 4, total)
	for _, seconds := range []int{-1, 86401} {
		require.Error(t, st.SaveItemAnimationSettings(ctx, store.ItemAnimationSettings{IntervalSeconds: seconds}))
	}
}

func TestAnimationIntervalConcurrentCompletionAndPendingEffects(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	require.NoError(t, st.SaveItemAnimationSettings(ctx, store.ItemAnimationSettings{IntervalSeconds: 60}))
	var wg sync.WaitGroup
	errs := make(chan error, 24)
	for i := range 24 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			at := time.Now()
			errs <- insertAnimationReceipt(st, fmt.Sprint(i), 2, &at)
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	receipts, err := st.RecentItemEffects(ctx, 2)
	require.NoError(t, err)
	require.Len(t, receipts, 1)
	// A duplicate or a retry cannot consume another notification slot.
	at := time.Now()
	require.NoError(t, insertAnimationReceipt(st, receipts[0].ID, 2, &at))
	require.NoError(t, insertAnimationReceipt(st, "pending", 2, nil))
	tx, err := st.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE item_effect_receipts SET completed_at=clock_timestamp() WHERE id='pending'`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	receipts, err = st.RecentItemEffects(ctx, 2)
	require.NoError(t, err)
	require.Len(t, receipts, 1)
	require.NoError(t, st.SaveItemAnimationSettings(ctx, store.ItemAnimationSettings{IntervalSeconds: 0}))
	for i := range 3 {
		at = time.Now()
		require.NoError(t, insertAnimationReceipt(st, fmt.Sprintf("unlimited-%d", i), 2, &at))
	}
	receipts, err = st.RecentItemEffects(ctx, 2)
	require.NoError(t, err)
	require.Len(t, receipts, 4)
}

func TestAnimationIntervalDoesNotSuppressRewardsOrItemConsumption(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	require.NoError(t, st.SaveItemAnimationSettings(ctx, store.ItemAnimationSettings{IntervalSeconds: 60}))
	id, err := st.UpsertItem("throttled-points", "Points", "", "grant_points", `{"points":3}`)
	require.NoError(t, err)
	configureUseAnimation(t, st, id)
	require.NoError(t, st.AddUserItems(2, id, 3))
	rule := gameplayRule("throttled reward", 0)
	rule.Action = store.EventAction{Kind: "item_effect", ItemID: id, Quantity: 1, ConsumeItem: true}
	saveGameplayRule(t, st, rule)
	for i := range 3 {
		receiveGameplayEvent(t, st, gameplayEvent(fmt.Sprintf("throttled-%d", i)))
	}
	drainGameplayEvents(t, st)
	receipts, err := st.RecentItemEffects(ctx, 2)
	require.NoError(t, err)
	require.Len(t, receipts, 1)
	balance, err := st.GetPointsBalance(2)
	require.NoError(t, err)
	require.EqualValues(t, 9, balance.Balance)
	inventory, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Zero(t, inventory.TotalQuantity)
}
