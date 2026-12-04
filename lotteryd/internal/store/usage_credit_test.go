package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/effects"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
)

func creditRule(t *testing.T, st *store.Store, code, credit string, minPercent int) int64 {
	t.Helper()
	a := store.EventAction{Kind: "usage_credit", CreditConfig: effects.CreditConfig{Credit: credit, MinPercent: minPercent, ExhaustPercent: 10}}
	raw, err := json.Marshal(a)
	require.NoError(t, err)
	id, err := st.UpsertItem(code, code, "", "usage_credit", string(raw))
	require.NoError(t, err)
	require.NoError(t, st.AddUserItems(2, id, 1))
	r := gameplayRule(code, 1)
	r.EventType = "billing.completed"
	r.Action = store.EventAction{Kind: "item_effect", ItemID: id, Quantity: 1, ConsumeItem: true}
	saveGameplayRule(t, st, r)
	return id
}
func creditEvent(t *testing.T, st *store.Store, id, request, amount string) {
	t.Helper()
	e := gameplayEvent(id)
	e.Type = "billing.completed"
	e.Data = map[string]string{"api_key_id": "3", "source_id": request, "actual_cost": amount, "usage_credit_cost": amount, "billing_settled": "true"}
	receiveGameplayEvent(t, st, e)
}
func TestUsageCreditSelectsBestPersistsAndRetriesOnce(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	small := creditRule(t, st, "small", "0.1", 100)
	large := creditRule(t, st, "large", "1", 100)
	creditEvent(t, st, "credit1", "request1", "0.2")
	drainGameplayEvents(t, st)
	r, err := st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.NotNil(t, r)
	require.Equal(t, large, r.ItemID)
	require.Equal(t, "0.20000000", r.Amount)
	require.Equal(t, "0.80000000", r.RemainingCredit)
	page, err := st.EventLogs(ctx, "billing.completed", "pending", 1, 20, true)
	require.NoError(t, err)
	require.Equal(t, int64(1), page.Total)
	require.Equal(t, "0.20000000", page.Items[0]["amount"])

	require.Equal(t, int64(1), gameplayInventory(t, st, large))
	require.Equal(t, int64(1), gameplayInventory(t, st, small))
	require.Error(t, st.UseUserItem(2, large, 1, "test", "", "", nil))
	creditEvent(t, st, "duplicate-credit", "request1", "0.2")
	drainGameplayEvents(t, st)
	next, err := st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.Nil(t, next)
	require.NoError(t, st.FinishUsageCredit(ctx, r.EffectID, errors.New("temporary outage")))
	tx, err := st.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE usage_credit_jobs SET available_at=NOW()`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	next, err = st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.Equal(t, r, next)
	require.NoError(t, st.FinishUsageCredit(ctx, r.EffectID, nil))
	require.NoError(t, st.FinishUsageCredit(ctx, r.EffectID, errors.New("late failure")))
	creditEvent(t, st, "credit2", "request2", "0.8")
	drainGameplayEvents(t, st)
	next, err = st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.NotNil(t, next)
	require.Equal(t, large, next.ItemID)
	require.Equal(t, "0.80000000", next.Amount)
	require.Equal(t, "0.00000000", next.RemainingCredit)
	require.Zero(t, gameplayInventory(t, st, large))
}

func TestCalculatedUsageCreditWaitsForSettledSnapshotAndDeduplicatesCompletedEvent(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id := creditRule(t, st, "shield", "1", 100)
	rules, err := st.ListEventRules(ctx)
	require.NoError(t, err)
	calculated := rules[0]
	calculated.ID = 0
	calculated.EventType = "billing.calculated"
	calculated.Name = "calculated shield"
	_, err = st.SaveEventRule(ctx, calculated)
	require.NoError(t, err)
	for _, settled := range []string{"", "false", "true"} {
		e := gameplayEvent("calculated-shield-" + settled)
		e.Type = "billing.calculated"
		e.Data = map[string]string{"api_key_id": "3", "source_id": "shield-request", "actual_cost": "0.2", "usage_credit_cost": "0.2"}
		if settled != "" {
			e.Data["billing_settled"] = settled
		}
		receiveGameplayEvent(t, st, e)
		drainGameplayEvents(t, st)
		job, err := st.NextUsageCredit(ctx)
		require.NoError(t, err)
		if settled != "true" {
			require.Nil(t, job)
			continue
		}
		require.NotNil(t, job)
		require.Equal(t, id, job.ItemID)
		require.Equal(t, "0.20000000", job.Amount)
		require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
	}
	creditEvent(t, st, "completed-after-calculated", "shield-request", "0.2")
	drainGameplayEvents(t, st)
	job, err := st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.Nil(t, job)
	inventory, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Equal(t, "0.80000000", *inventory.Items[0].RemainingCredit)
	require.Equal(t, 1, inventory.Items[0].Quantity)
}
func TestUsageCreditConcurrentReservationsCannotOverspend(t *testing.T) {
	st := storetest.Open(t)
	id := creditRule(t, st, "credit", "1", 50)
	for i := range 20 {
		creditEvent(t, st, fmt.Sprintf("event%d", i), fmt.Sprintf("request%d", i), "1")
	}
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				worked, err := st.ProcessNextEvent(context.Background())
				if err != nil {
					errs <- err
					return
				}
				if !worked {
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	var sum int64
	var count int
	for {
		r, err := st.NextUsageCredit(context.Background())
		require.NoError(t, err)
		if r == nil {
			break
		}
		n, err := effects.Units(r.Amount)
		require.NoError(t, err)
		sum += n
		count++
		require.NoError(t, st.FinishUsageCredit(context.Background(), r.EffectID, nil))
	}
	require.Equal(t, int64(100000000), sum)
	require.LessOrEqual(t, count, 5)
	require.Zero(t, gameplayInventory(t, st, id))
}
func TestUsageCreditManagedConfigAndActiveSnapshot(t *testing.T) {
	st := storetest.Open(t)
	id := creditRule(t, st, "configured", "1", 100)
	require.NoError(t, st.SavePointsAsset(store.PointsAsset{ID: "art", Kind: "svg", MIME: "image/svg+xml", Data: []byte(`<svg/>`)}, 2))
	managed := store.ManagedItem{ID: id, Code: "configured", Name: "configured", CoverAsset: "art", ActiveAsset: "art", ExpiredAsset: "art", AnimationAsset: "art", Effect: &store.EventAction{Kind: "usage_credit", CreditConfig: effects.CreditConfig{Credit: "1", MinPercent: 100, ExhaustPercent: 10}}}
	_, err := st.SaveManagedItem(managed)
	require.NoError(t, err)
	creditEvent(t, st, "before-edit", "before-edit", "0.2")
	drainGameplayEvents(t, st)
	managed.Effect.Credit = "5"
	managed.Effect.MinPercent = 50
	_, err = st.SaveManagedItem(managed)
	require.NoError(t, err)
	creditEvent(t, st, "after-edit", "after-edit", "0.2")
	drainGameplayEvents(t, st)
	tx, err := st.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	var remaining int64
	require.NoError(t, tx.QueryRow(`SELECT remaining_units FROM user_item_credit WHERE user_id=2 AND item_id=$1`, id).Scan(&remaining))
	require.Equal(t, int64(60000000), remaining)
	require.NoError(t, tx.Rollback())
	managed.Effect = &store.EventAction{Kind: "none"}
	_, err = st.SaveManagedItem(managed)
	require.Error(t, err)
	managed.Effect = &store.EventAction{Kind: "usage_credit", CreditConfig: effects.CreditConfig{Credit: "1", MinPercent: 0, ExhaustPercent: 10}}
	_, err = st.SaveManagedItem(managed)
	require.Error(t, err)
}

func TestUsageCreditDoesNotReserveForUnchargedSimpleMode(t *testing.T) {
	st := storetest.Open(t)
	id := creditRule(t, st, "credit", "1", 50)
	e := gameplayEvent("simple-mode")
	e.Type = "billing.completed"
	e.Data = map[string]string{"api_key_id": "3", "source_id": "request", "actual_cost": "0.12713218000000001", "usage_credit_cost": "0", "billing_settled": "true"}
	receiveGameplayEvent(t, st, e)
	drainGameplayEvents(t, st)
	r, err := st.NextUsageCredit(context.Background())
	require.NoError(t, err)
	require.Nil(t, r)
	require.Equal(t, int64(1), gameplayInventory(t, st, id))
}

func TestUsageCreditConfigurationAcceptsAnyActiveEventAndChecksRuntimeData(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id := creditRule(t, st, "any-event-shield", "1", 100)
	rules, err := st.ListEventRules(ctx)
	require.NoError(t, err)
	r := rules[0]
	r.EventType = "user.logged_in"
	_, err = st.SaveEventRule(ctx, r)
	require.NoError(t, err)
	e := gameplayEvent("login-without-charge")
	e.Type = "user.logged_in"
	receiveGameplayEvent(t, st, e)
	drainGameplayEvents(t, st)
	job, err := st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.Nil(t, job)
	require.Equal(t, int64(1), gameplayInventory(t, st, id))
	page, err := st.EventLogs(ctx, "user.logged_in", "skipped", 1, 20, true)
	require.NoError(t, err)
	require.Equal(t, int64(1), page.Total)
	e.ID = "login-with-charge"
	e.Data = map[string]string{"api_key_id": "3", "source_id": "any-event-request", "actual_cost": "0.2", "usage_credit_cost": "0.2", "billing_settled": "true"}
	receiveGameplayEvent(t, st, e)
	drainGameplayEvents(t, st)
	job, err = st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.Equal(t, "0.20000000", job.Amount)
	require.Equal(t, "0.80000000", job.RemainingCredit)
}
