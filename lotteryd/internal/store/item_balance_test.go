package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/effects"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
)

func TestManagedBalanceItemPersistsAmountAndScope(t *testing.T) {
	st := storetest.Open(t)
	require.NoError(t, st.SavePointsAsset(store.PointsAsset{ID: "balance-art", Kind: "svg", MIME: "image/svg+xml", Data: []byte(`<svg/>`)}, 2))
	it := store.ManagedItem{Code: "balance-save", Name: "Balance", CoverAsset: "balance-art", ActiveAsset: "balance-art", ExpiredAsset: "balance-art", AnimationAsset: "balance-art", UsageScope: &effects.ItemUsageScope{LongContextOnly: true}, Effect: &store.EventAction{Kind: "grant_balance", Amount: "0.12345678"}}
	saved, err := st.SaveManagedItem(it)
	require.NoError(t, err)
	items, err := st.ListManagedItems()
	require.NoError(t, err)
	require.Equal(t, "0.12345678", items[0].Effect.Amount)
	require.True(t, items[0].UsageScope.LongContextOnly)
	saved.Effect = &store.EventAction{Kind: "grant_balance", Amount: "0.000000001"}
	_, err = st.SaveManagedItem(saved)
	require.ErrorIs(t, err, store.ErrInvalidShopData)
	saved.Effect.Amount = "2"
	_, err = st.SaveManagedItem(saved)
	require.NoError(t, err)
}

func TestBalanceItemScopeConsumptionSnapshotAndRetry(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id, err := st.UpsertItem("balance", "Balance", "", "grant_balance", `{"amount":"0.12345678"}`)
	require.NoError(t, err)
	require.NoError(t, st.AddUserItems(2, id, 1))
	setItemSQL(t, st, id, `UPDATE items SET usage_scope='{"long_context_only":true}',use_mode='active' WHERE id=$1`)
	rule := gameplayRule("余额道具", 0)
	rule.Action = store.EventAction{Kind: "item_effect", ItemID: id, Quantity: 1, ConsumeItem: true}
	saveGameplayRule(t, st, rule)
	_, err = st.ActivateInventory(ctx, 2, store.InventoryActivation{RequestID: "12345678-1234-1234-1234-123456789001", ItemID: id})
	require.NoError(t, err)
	for _, flag := range []string{"", "false", "true"} {
		e := gameplayEvent("balance-" + flag)
		e.Data["long_context_billing_applied"] = flag
		receiveGameplayEvent(t, st, e)
		if flag == "true" {
			// A queued reward retains the amount at event receipt time.
			setItemSQL(t, st, id, `UPDATE items SET params_json='{"amount":"9"}' WHERE id=$1`)
		}
		drainGameplayEvents(t, st)
		job, err := st.NextItemBalance(ctx)
		require.NoError(t, err)
		if flag != "true" {
			require.Nil(t, job)
			require.EqualValues(t, 1, gameplayInventory(t, st, id))
			continue
		}
		require.NotNil(t, job)
		require.Equal(t, "0.12345678", job.Amount)
		require.EqualValues(t, 2, job.UserID)
		require.EqualValues(t, 0, gameplayInventory(t, st, id))
		require.NoError(t, st.FinishItemBalance(ctx, job.EffectID, errors.New("offline")))
		logs, err := st.EventLogs(ctx, e.Type, "pending", 1, 20, true)
		require.NoError(t, err)
		require.EqualValues(t, 1, logs.Total)
		require.Equal(t, "0.12345678", logs.Items[0]["amount"])
		setItemSQL(t, st, id, `UPDATE item_balance_jobs SET available_at=NOW() WHERE (payload->>'item_id')::bigint=$1`)
		retry, err := st.NextItemBalance(ctx)
		require.NoError(t, err)
		require.Equal(t, job, retry)
		require.NoError(t, st.FinishItemBalance(ctx, job.EffectID, nil))
		require.NoError(t, st.FinishItemBalance(ctx, job.EffectID, nil))
		receiveGameplayEvent(t, st, e)
		drainGameplayEvents(t, st)
		job, err = st.NextItemBalance(ctx)
		require.NoError(t, err)
		require.Nil(t, job)
		logs, err = st.EventLogs(ctx, e.Type, "applied", 1, 20, true)
		require.NoError(t, err)
		require.EqualValues(t, 1, logs.Total)
	}
	page, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Equal(t, "grant_balance", page.Items[0].Effect.Kind)
	require.Equal(t, "9", page.Items[0].Effect.Amount)
}

func TestBalanceItemRejectsInvalidAmountWithoutConsumingStock(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id, err := st.UpsertItem("invalid-balance", "Balance", "", "grant_balance", `{"amount":"0"}`)
	require.NoError(t, err)
	require.NoError(t, st.AddUserItems(2, id, 1))
	rule := gameplayRule("invalid balance", 0)
	rule.Action = store.EventAction{Kind: "item_effect", ItemID: id, Quantity: 1, ConsumeItem: true}
	_, err = st.SaveEventRule(ctx, rule)
	require.Error(t, err)
	setItemSQL(t, st, id, `UPDATE items SET params_json='{"amount":"1"}' WHERE id=$1`)
	saveGameplayRule(t, st, rule)
	setItemSQL(t, st, id, `UPDATE items SET params_json='{"amount":"-1"}' WHERE id=$1`)
	receiveGameplayEvent(t, st, gameplayEvent("invalid-amount"))
	drainGameplayEvents(t, st)
	require.EqualValues(t, 1, gameplayInventory(t, st, id))
	job, err := st.NextItemBalance(ctx)
	require.NoError(t, err)
	require.Nil(t, job)
}
