package store_test

import (
	"context"
	"fmt"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
	"sync"
	"testing"
	"time"
)

func setItemSQL(t *testing.T, st *store.Store, id int64, sql string) {
	t.Helper()
	tx, err := st.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(sql, id)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
}
func TestActiveCreditRequiresEnableAndRetainsPartialUseButNeverActivatesNextUnitOnRetry(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id := creditRule(t, st, "active-credit", "1", 100)
	require.NoError(t, st.AddUserItems(2, id, 1))
	setItemSQL(t, st, id, `UPDATE items SET use_mode='active' WHERE id=$1`)
	creditEvent(t, st, "not-enabled", "not-enabled", "0.2")
	drainGameplayEvents(t, st)
	job, err := st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.Nil(t, job)
	old := gameplayEvent("queued-before-enable")
	old.Type = "billing.completed"
	old.Data = map[string]string{"api_key_id": "3", "source_id": old.ID, "usage_credit_cost": "0.2", "billing_settled": "true"}
	activation := store.InventoryActivation{RequestID: "12345678-1234-1234-1234-123456789001", ItemID: id}
	applied, err := st.ActivateInventory(ctx, 2, activation)
	require.NoError(t, err)
	require.True(t, applied)
	page, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.True(t, page.Items[0].Using)
	require.Equal(t, 2, page.Items[0].Quantity)
	job, err = st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.Nil(t, job)
	receiveGameplayEvent(t, st, old)
	drainGameplayEvents(t, st)
	job, err = st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.Nil(t, job)
	for i, amount := range []string{"0.2", "0.8"} {
		creditEvent(t, st, fmt.Sprintf("active-%d", i), fmt.Sprintf("active-%d", i), amount)
		drainGameplayEvents(t, st)
		job, err = st.NextUsageCredit(ctx)
		require.NoError(t, err)
		require.NotNil(t, job)
		require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
		page, err = st.Inventory(ctx, 2, 1, 20)
		require.NoError(t, err)
		for _, it := range page.Items {
			if !it.Expired {
				require.Equal(t, i == 0, it.Using)
				require.Equal(t, 2-i, it.Quantity)
			}
		}
	}
	applied, err = st.ActivateInventory(ctx, 2, activation)
	require.NoError(t, err)
	require.False(t, applied)
	creditEvent(t, st, "next-not-enabled", "next-not-enabled", "0.2")
	drainGameplayEvents(t, st)
	job, err = st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.Nil(t, job)
	activation.RequestID = "12345678-1234-1234-1234-123456789002"
	applied, err = st.ActivateInventory(ctx, 2, activation)
	require.NoError(t, err)
	require.True(t, applied)
}

func TestActiveItemConcurrentEnableAndOrdinaryEventConsumption(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id, err := st.UpsertItem("active-points", "Points", "", "grant_points", `{"points":3}`)
	require.NoError(t, err)
	require.NoError(t, st.AddUserItems(2, id, 2))
	setItemSQL(t, st, id, `UPDATE items SET use_mode='active',usage_scope='{"models":["neon"],"cache_rate_below":50,"first_token_above_ms":1000}' WHERE id=$1`)
	r := gameplayRule("active points", 1)
	r.Action = store.EventAction{Kind: "item_effect", ItemID: id, Quantity: 1, ConsumeItem: true}
	saveGameplayRule(t, st, r)
	var wg sync.WaitGroup
	results := make(chan bool, 5)
	errs := make(chan error, 5)
	for i := range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, e := st.ActivateInventory(ctx, 2, store.InventoryActivation{RequestID: fmt.Sprintf("12345678-1234-1234-1234-%012d", i), ItemID: id})
			results <- v
			errs <- e
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	n := 0
	for v := range results {
		if v {
			n++
		}
	}
	for e := range errs {
		require.NoError(t, e)
	}
	require.Equal(t, 1, n)
	// Request-dependent conditions are checked at event time, not when enabling.
	receiveGameplayEvent(t, st, gameplayEvent("metrics-missing"))
	drainGameplayEvents(t, st)
	wantGameplayPoints(t, st, 0)
	for i := range 2 {
		e := gameplayEvent(fmt.Sprintf("active-point-%d", i))
		e.Data = map[string]string{"model": "neon", "input_tokens": "80", "cache_creation_tokens": "0", "cache_read_tokens": "20", "first_token_ms": "1001"}
		receiveGameplayEvent(t, st, e)
		drainGameplayEvents(t, st)
	}
	wantGameplayPoints(t, st, 3)
	require.EqualValues(t, 1, gameplayInventory(t, st, id))
}

func TestActivationRejectsInvalidStockModeAndSchedule(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id, err := st.UpsertItem("enable-check", "Points", "", "grant_points", `{"points":3}`)
	require.NoError(t, err)
	c := store.InventoryActivation{RequestID: "12345678-1234-1234-1234-123456789001", ItemID: id}
	_, err = st.ActivateInventory(ctx, 2, c)
	require.Error(t, err) // Passive.
	setItemSQL(t, st, id, `UPDATE items SET use_mode='active' WHERE id=$1`)
	_, err = st.ActivateInventory(ctx, 2, c)
	require.ErrorIs(t, err, store.ErrInsufficientItem)
	require.NoError(t, st.AddUserItems(2, id, 1))
	c.BatchID = 99
	_, err = st.ActivateInventory(ctx, 2, c)
	require.ErrorIs(t, err, store.ErrInsufficientItem)
	c.BatchID = 0
	setItemSQL(t, st, id, `UPDATE items SET status='disabled' WHERE id=$1`)
	_, err = st.ActivateInventory(ctx, 2, c)
	require.Error(t, err)
	setItemSQL(t, st, id, `UPDATE items SET status='active',usage_scope='{"time_window":{"mode":"date","start_date":"2000-01-01","start_time":"00:00","end_time":"00:00"}}' WHERE id=$1`)
	_, err = st.ActivateInventory(ctx, 2, c)
	require.Error(t, err)
	setItemSQL(t, st, id, `UPDATE items SET usage_scope='{}' WHERE id=$1`)
	tx, err := st.Begin()
	require.NoError(t, err)
	var batch int64
	err = tx.QueryRow(`INSERT INTO user_item_batches(user_id,item_id,quantity,expires_at) VALUES(2,$1,1,$2) RETURNING id`, id, time.Now().Add(-time.Hour)).Scan(&batch)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	c.BatchID = batch
	_, err = st.ActivateInventory(ctx, 2, c)
	require.ErrorIs(t, err, store.ErrInsufficientItem)
}
