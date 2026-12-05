package store_test

import (
	"context"
	"encoding/json"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/effects"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
	"testing"
	"time"
)

func TestCreditTimeWindowUsesEventTimeAndFallsBackWithoutConsumingOutsideWindow(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	first := creditRule(t, st, "time-first", "1", 100)
	second := creditRule(t, st, "time-fallback", "0.1", 100)
	zone := time.FixedZone("CST", 8*3600)
	day := time.Now().In(zone).AddDate(0, 0, -1)
	window := effects.ItemUsageScope{TimeWindow: &effects.ItemTimeWindow{Mode: "date", StartDate: day.Format("2006-01-02"), StartTime: "09:00", EndTime: "10:00"}}
	raw, err := json.Marshal(window)
	require.NoError(t, err)
	tx, err := st.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE items SET usage_scope=$2 WHERE id=$1`, first, raw)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	for i, hour := range []int{8, 9} {
		e := gameplayEvent([]string{"time-outside", "time-inside"}[i])
		e.Type = "billing.completed"
		e.OccurredAt = time.Date(day.Year(), day.Month(), day.Day(), hour, 30, 0, 0, zone)
		e.Data = map[string]string{"api_key_id": "3", "source_id": e.ID, "actual_cost": "0.01", "usage_credit_cost": "0.01", "billing_settled": "true"}
		receiveGameplayEvent(t, st, e)
		drainGameplayEvents(t, st)
		job, err := st.NextUsageCredit(ctx)
		require.NoError(t, err)
		require.NotNil(t, job)
		if hour == 8 {
			require.Equal(t, second, job.ItemID)
		} else {
			require.Equal(t, first, job.ItemID)
		}
		require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
	}
}

func TestManagedItemPersistsScopeAndOldClientsCannotSilentlyClearIt(t *testing.T) {
	st := storetest.Open(t)
	require.NoError(t, st.SavePointsAsset(store.PointsAsset{ID: "scope-art", Kind: "svg", MIME: "image/svg+xml", Data: []byte(`<svg/>`)}, 2))
	scope := &effects.ItemUsageScope{DeductionLimit: &effects.ItemDeductionLimit{Amount: "0.10000001", Duration: 2, Unit: "day"}, Models: []string{"neon", "flash"}, RequestTypes: []string{"sync", "stream"}, BillingModes: []string{"token", "image"}, GroupIDs: []int64{174, 175}}
	it, err := st.SaveManagedItem(store.ManagedItem{Code: "scope-save", Name: "Scoped", CoverAsset: "scope-art", ActiveAsset: "scope-art", ExpiredAsset: "scope-art", AnimationAsset: "scope-art", UsageScope: scope})
	require.NoError(t, err)
	items, err := st.ListManagedItems()
	require.NoError(t, err)
	require.Equal(t, scope, items[0].UsageScope)
	it.UsageScope = nil
	_, err = st.SaveManagedItem(it)
	require.NoError(t, err)
	items, err = st.ListManagedItems()
	require.NoError(t, err)
	require.Equal(t, scope, items[0].UsageScope)
	it.UsageScope = &effects.ItemUsageScope{RequestTypes: []string{"unknown"}}
	_, err = st.SaveManagedItem(it)
	require.ErrorIs(t, err, store.ErrInvalidShopData)
	it.UsageScope = &effects.ItemUsageScope{}
	_, err = st.SaveManagedItem(it)
	require.NoError(t, err)
	items, err = st.ListManagedItems()
	require.NoError(t, err)
	require.Empty(t, items[0].UsageScope.Models)
}

func TestRestrictedCreditSkipsScopeMismatchBeforeChoosingNextEligibleItem(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	first := creditRule(t, st, "restricted", "1", 100)
	second := creditRule(t, st, "fallback", "0.1", 100)
	tx, err := st.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE items SET usage_scope='{"models":["neon","flash"],"request_types":["stream","sync"],"billing_modes":["token","image"],"group_ids":[174,175]}' WHERE id=$1`, first)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	for i, matched := range []bool{false, true} {
		e := gameplayEvent([]string{"scope-mismatch", "scope-match"}[i])
		e.Type = "billing.completed"
		e.Data = map[string]string{"api_key_id": "3", "source_id": e.ID, "actual_cost": "0.04", "usage_credit_cost": "0.04", "billing_settled": "true", "model": "flash", "request_type": "stream", "billing_mode": "token", "group_id": "175"}
		if !matched {
			e.Data["request_type"] = "live"
		}
		receiveGameplayEvent(t, st, e)
		drainGameplayEvents(t, st)
		job, err := st.NextUsageCredit(ctx)
		require.NoError(t, err)
		require.NotNil(t, job)
		if matched {
			require.Equal(t, first, job.ItemID)
		} else {
			require.Equal(t, second, job.ItemID)
		}
		require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
	}
}

func TestRestrictedOrdinaryItemRequiresFactsAndDoesNotConsumeOnMismatch(t *testing.T) {
	st := storetest.Open(t)
	id, err := st.UpsertItem("scope-ordinary", "Scoped", "", "grant_points", `{"points":3}`)
	require.NoError(t, err)
	require.NoError(t, st.AddUserItems(2, id, 2))
	tx, err := st.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE items SET usage_scope='{"models":["neon"],"group_ids":[174]}' WHERE id=$1`, id)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	require.Error(t, st.UseUserItem(2, id, 1, "test", "missing", "", nil))
	require.Error(t, st.UseUserItem(2, id, 1, "test", "wrong", "", map[string]string{"model": "neon", "group_id": "175"}))
	require.NoError(t, st.UseUserItem(2, id, 1, "test", "right", "", map[string]string{"model": "neon", "group_id": "174"}))
	page, err := st.Inventory(context.Background(), 2, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, page.TotalQuantity)
	r := gameplayRule("scope effect", 1)
	r.Action = store.EventAction{Kind: "item_effect", ItemID: id, Quantity: 1, ConsumeItem: true}
	saveGameplayRule(t, st, r)
	receiveGameplayEvent(t, st, gameplayEvent("effect-without-facts"))
	drainGameplayEvents(t, st)
	wantGameplayPoints(t, st, 0)
}
