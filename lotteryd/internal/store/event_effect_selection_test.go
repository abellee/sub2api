package store_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
)

func effectSelectionRule(t *testing.T, st *store.Store, kind string) store.EventRule {
	t.Helper()
	r := gameplayRule("Select owned "+kind, 1)
	if kind == "usage_credit" {
		r.EventType = "billing.completed"
	}
	r.Action = store.EventAction{Kind: "item_effect", EffectKind: kind, Quantity: 1, ConsumeItem: true}
	return saveGameplayRule(t, st, r)
}

func ownedEffectItem(t *testing.T, st *store.Store, code, kind, params string) int64 {
	t.Helper()
	id, err := st.UpsertItem(code, code, "", kind, params)
	require.NoError(t, err)
	require.NoError(t, st.AddUserItems(2, id, 1))
	return id
}

func TestEffectSelectionUsesOwnedDenominationSnapshotAndOneReceipt(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	_, err := st.UpsertItem("unowned-half", "Half", "", "usage_credit", `{"credit":"0.5","min_percent":100,"exhaust_percent":10}`)
	require.NoError(t, err)
	id := ownedEffectItem(t, st, "owned-dollar", "usage_credit", `{"credit":"1","min_percent":100,"exhaust_percent":10}`)
	r := effectSelectionRule(t, st, "usage_credit")
	creditEvent(t, st, "owned-effect", "owned-charge", "2")
	// Changes made after reception cannot change an already queued effect's face value.
	setItemSQL(t, st, id, `UPDATE items SET params_json='{"credit":"10","min_percent":100,"exhaust_percent":10}' WHERE id=$1`)
	drainGameplayEvents(t, st)
	job, err := st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.Equal(t, id, job.ItemID)
	require.Equal(t, "1.00000000", job.Amount)
	require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
	creditEvent(t, st, "owned-effect", "owned-charge", "2")
	drainGameplayEvents(t, st)
	job, err = st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.Nil(t, job)
	logs, err := st.EventLogs(ctx, "billing.completed", "", 1, 20, true)
	require.NoError(t, err)
	require.EqualValues(t, 1, logs.Total)
	rules, err := st.ListEventRules(ctx)
	require.NoError(t, err)
	require.Equal(t, r.ID, rules[0].ID)
	require.EqualValues(t, 1, rules[0].TotalTriggered)
}

func TestEffectSelectionKeepsCreditExpiryRankingAndScopeFallback(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	small := ownedEffectItem(t, st, "half", "usage_credit", `{"credit":"0.5","min_percent":100,"exhaust_percent":10}`)
	large := ownedEffectItem(t, st, "dollar", "usage_credit", `{"credit":"1","min_percent":100,"exhaust_percent":10}`)
	// This higher-valued owned item cannot be used for this request's model.
	wrong := ownedEffectItem(t, st, "wrong-model", "usage_credit", `{"credit":"5","min_percent":100,"exhaust_percent":10}`)
	setItemSQL(t, st, wrong, `UPDATE items SET usage_scope='{"models":["other"]}' WHERE id=$1`)
	effectSelectionRule(t, st, "usage_credit")
	creditEvent(t, st, "equal-expiry", "rank-charge-1", "0.6")
	drainGameplayEvents(t, st)
	job, err := st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.Equal(t, large, job.ItemID)
	require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
	datedGrant(t, st, small, 1, 5, "minute", "expiring-half")
	creditEvent(t, st, "early-expiry", "rank-charge-2", "0.1")
	drainGameplayEvents(t, st)
	job, err = st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.Equal(t, small, job.ItemID)
	require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
	// A full deduction window must allow another eligible denomination to be selected.
	setItemSQL(t, st, small, `UPDATE items SET usage_scope='{"deduction_limits":[{"amount":"0.1","duration":1,"unit":"hour"}]}' WHERE id=$1`)
	creditEvent(t, st, "window-fallback", "rank-charge-3", "0.1")
	drainGameplayEvents(t, st)
	job, err = st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.Equal(t, large, job.ItemID)
}

func TestEffectSelectionSkipsExpiredDisabledAndUnactivatedItems(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	expired := ownedEffectItem(t, st, "expired-selection", "grant_points", `{"points":100}`)
	// Remove permanent stock so only an expired batch remains.
	setItemSQL(t, st, expired, `UPDATE user_items SET quantity=0 WHERE item_id=$1`)
	datedGrant(t, st, expired, 1, 1, "minute", "expired-selection-batch")
	expireBatches(t, st, expired)
	disabled := ownedEffectItem(t, st, "disabled-selection", "grant_points", `{"points":200}`)
	setItemSQL(t, st, disabled, `UPDATE items SET status='disabled' WHERE id=$1`)
	active := ownedEffectItem(t, st, "active-selection", "grant_points", `{"points":3}`)
	setItemSQL(t, st, active, `UPDATE items SET use_mode='active' WHERE id=$1`)
	effectSelectionRule(t, st, "grant_points")
	receiveGameplayEvent(t, st, gameplayEvent("no-eligible-items"))
	drainGameplayEvents(t, st)
	wantGameplayPoints(t, st, 0)
	logs, err := st.EventLogs(ctx, "announcement.read", "skipped", 1, 20, true)
	require.NoError(t, err)
	require.EqualValues(t, 1, logs.Total)
	_, err = st.ActivateInventory(ctx, 2, store.InventoryActivation{ItemID: active, RequestID: "12345678-1234-1234-1234-123456789012"})
	require.NoError(t, err)
	receiveGameplayEvent(t, st, gameplayEvent("activated-selection"))
	drainGameplayEvents(t, st)
	wantGameplayPoints(t, st, 3)
}

func TestEffectSelectionOtherEffectsKeepTheirOwnValuesAndRecipients(t *testing.T) {
	for _, kind := range []string{"grant_points", "grant_balance", "grant_item"} {
		t.Run(kind, func(t *testing.T) {
			st := storetest.Open(t)
			ctx := context.Background()
			params := `{"points":7}`
			target, err := st.UpsertItem("reward-target", "Reward", "", "", "{}")
			require.NoError(t, err)
			if kind == "grant_balance" {
				params = `{"amount":"0.12345678"}`
			}
			if kind == "grant_item" {
				params = fmt.Sprintf(`{"item_id":%d,"quantity":3}`, target)
			}
			id := ownedEffectItem(t, st, "selected-"+kind, kind, params)
			effectSelectionRule(t, st, kind)
			receiveGameplayEvent(t, st, gameplayEvent("other-effect"))
			drainGameplayEvents(t, st)
			switch kind {
			case "grant_points":
				wantGameplayPoints(t, st, 7)
			case "grant_balance":
				job, err := st.NextItemBalance(ctx)
				require.NoError(t, err)
				require.NotNil(t, job)
				require.Equal(t, "0.12345678", job.Amount)
				require.Equal(t, id, job.ItemID)
			case "grant_item":
				page, err := st.Inventory(ctx, 2, 1, 20)
				require.NoError(t, err)
				require.EqualValues(t, 3, page.TotalQuantity)
			}
		})
	}
}

func TestEffectSelectionDoesNotMultiplyProbabilityAndUserLimits(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	for i := range 5 {
		ownedEffectItem(t, st, fmt.Sprint("probability-", i), "grant_points", `{"points":3}`)
	}
	r := effectSelectionRule(t, st, "grant_points")
	r.Probability = 0
	saveGameplayRule(t, st, r)
	receiveGameplayEvent(t, st, gameplayEvent("miss-selection"))
	drainGameplayEvents(t, st)
	logs, err := st.EventLogs(ctx, "announcement.read", "missed", 1, 20, true)
	require.NoError(t, err)
	require.EqualValues(t, 1, logs.Total)
	r.Probability = 1000000
	r.UserLimit = 1
	saveGameplayRule(t, st, r)
	for i := range 2 {
		receiveGameplayEvent(t, st, gameplayEvent(fmt.Sprint("limited-selection-", i)))
	}
	drainGameplayEvents(t, st)
	wantGameplayPoints(t, st, 3)
	logs, err = st.EventLogs(ctx, "announcement.read", "limited", 1, 20, true)
	require.NoError(t, err)
	require.EqualValues(t, 1, logs.Total)
}

func TestMultipleEffectSelectionsUseRemainingStockAndKeepSeparateActionReceipts(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	ownedEffectItem(t, st, "first-points", "grant_points", `{"points":3}`)
	ownedEffectItem(t, st, "second-points", "grant_points", `{"points":7}`)
	r := gameplayRule("two owned effects", 1)
	r.Actions = []store.EventRuleAction{
		{EventAction: store.EventAction{Kind: "item_effect", EffectKind: "grant_points", Quantity: 1, ConsumeItem: true}, Probability: 1000000},
		{EventAction: store.EventAction{Kind: "item_effect", EffectKind: "grant_points", Quantity: 1, ConsumeItem: true}, Probability: 1000000},
	}
	saveGameplayRule(t, st, r)
	receiveGameplayEvent(t, st, gameplayEvent("two-action-selection"))
	drainGameplayEvents(t, st)
	wantGameplayPoints(t, st, 10)
	logs, err := st.EventLogs(ctx, "announcement.read", "applied", 1, 20, true)
	require.NoError(t, err)
	require.EqualValues(t, 2, logs.Total)
	rules, err := st.ListEventRules(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1, rules[0].TotalTriggered)
}

func TestEffectSelectionAndSpecificCreditStillDeduplicateConcurrentCharges(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id := creditRule(t, st, "specific-credit", "0.5", 100)
	ownedEffectItem(t, st, "larger-credit", "usage_credit", `{"credit":"1","min_percent":100,"exhaust_percent":10}`)
	effectSelectionRule(t, st, "usage_credit")
	for i := range 8 {
		creditEvent(t, st, fmt.Sprint("concurrent-selection-", i), "one-charge", "0.6")
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := st.ProcessNextEvent(ctx); errs <- err }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	drainGameplayEvents(t, st)
	job, err := st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.NotEqual(t, id, job.ItemID)
	require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
	job, err = st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.Nil(t, job)
}

func TestEffectSelectionValidationAndForgedSnapshotAreRejected(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	for _, kind := range []string{"usage_credit", "grant_points", "grant_balance", "grant_item"} {
		r := gameplayRule("valid selection", 1)
		r.Action = store.EventAction{Kind: "item_effect", EffectKind: kind, Quantity: 1, ConsumeItem: true}
		r.EffectItems = []store.EventEffectItem{{ItemID: 999, Effect: store.EventAction{Kind: "grant_points", Points: 999}}}
		saved, err := st.SaveEventRule(ctx, r)
		require.NoError(t, err)
		require.Empty(t, saved.EffectItems)
		for _, mutate := range []func(*store.EventRule){func(r *store.EventRule) { r.Action.ItemID = 1 }, func(r *store.EventRule) { r.Action.Quantity = 2 }, func(r *store.EventRule) { r.Action.ConsumeItem = false }, func(r *store.EventRule) { r.Action.EffectKind = "unknown" }, func(r *store.EventRule) { r.Action.Kind = "grant_item" }} {
			invalid := r
			mutate(&invalid)
			_, err := st.SaveEventRule(ctx, invalid)
			require.Error(t, err)
		}
		if kind == "usage_credit" {
			r.Recipient = "inviter"
			_, err := st.SaveEventRule(ctx, r)
			require.Error(t, err)
		}
	}
}
