package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
)

func TestEffectAnimationConfigPersistsAndDoesNotExposeSeparateUseArtwork(t *testing.T) {
	st := storetest.Open(t)
	asset := "use-art"
	require.NoError(t, st.SavePointsAsset(store.PointsAsset{ID: asset, Kind: "svg", MIME: "image/svg+xml", Data: []byte(`<svg/>`)}, 2))
	it := store.ManagedItem{Code: "use-animation", Name: "Use", CoverAsset: asset, ActiveAsset: asset, ExpiredAsset: asset, AnimationAsset: asset, UseAnimationAsset: &asset, AnimationTarget: "points_sidebar"}
	saved, err := st.SaveManagedItem(it)
	require.NoError(t, err)
	items, err := st.ListManagedItems()
	require.NoError(t, err)
	require.Equal(t, asset, items[0].AnimationAsset)
	require.Nil(t, items[0].UseAnimationAsset)
	require.Equal(t, "points_sidebar", items[0].AnimationTarget)
	saved.UseAnimationAsset = nil
	saved.AnimationTarget = ""
	_, err = st.SaveManagedItem(saved)
	require.NoError(t, err)
	items, err = st.ListManagedItems()
	require.NoError(t, err)
	require.Equal(t, asset, items[0].AnimationAsset)
	page, err := st.Inventory(context.Background(), 2, 1, 20)
	require.NoError(t, err)
	require.Empty(t, page.Items)
	require.NoError(t, st.AddUserItems(2, saved.ID, 1))
	page, err = st.Inventory(context.Background(), 2, 1, 20)
	require.NoError(t, err)
	require.Equal(t, asset, page.Items[0].AnimationAsset)
	require.Equal(t, "points_sidebar", page.Items[0].AnimationTarget)
	saved.AnimationTarget = "arbitrary-selector"
	_, err = st.SaveManagedItem(saved)
	require.ErrorIs(t, err, store.ErrInvalidShopData)
	saved.AnimationTarget = "items_overview"
	missing := "missing"
	saved.AnimationAsset = missing
	_, err = st.SaveManagedItem(saved)
	require.ErrorIs(t, err, store.ErrInvalidShopData)
	saved.AnimationAsset = asset
	empty := ""
	saved.UseAnimationAsset = &empty
	_, err = st.SaveManagedItem(saved)
	require.NoError(t, err)
	items, err = st.ListManagedItems()
	require.NoError(t, err)
	require.Equal(t, asset, items[0].AnimationAsset)
	require.Nil(t, items[0].UseAnimationAsset)
	for _, target := range []string{"none", "bottom_right"} {
		saved.AnimationTarget = target
		_, err = st.SaveManagedItem(saved)
		require.NoError(t, err)
		items, err = st.ListManagedItems()
		require.NoError(t, err)
		require.Equal(t, target, items[0].AnimationTarget)
		page, err = st.Inventory(context.Background(), 2, 1, 20)
		require.NoError(t, err)
		require.Equal(t, target, page.Items[0].AnimationTarget)
	}
}

func configureUseAnimation(t *testing.T, st *store.Store, id int64) {
	setItemSQL(t, st, id, `UPDATE items SET animation_asset='use-art',animation_target='balance',cover_asset='cover' WHERE id=$1`)
}

func TestBalanceAnimationWaitsForSettlementAndNeverRepeatsOnRetry(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id, err := st.UpsertItem("animation-balance", "Balance", "", "grant_balance", `{"amount":"0.1"}`)
	require.NoError(t, err)
	configureUseAnimation(t, st, id)
	require.NoError(t, st.AddUserItems(2, id, 1))
	r := gameplayRule("balance animation", 0)
	r.Action = store.EventAction{Kind: "item_effect", ItemID: id, Quantity: 1, ConsumeItem: true}
	saveGameplayRule(t, st, r)
	e := gameplayEvent("animation-balance")
	receiveGameplayEvent(t, st, e)
	drainGameplayEvents(t, st)
	list, err := st.RecentItemEffects(ctx, 2)
	require.NoError(t, err)
	require.Empty(t, list)
	job, err := st.NextItemBalance(ctx)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.NoError(t, st.FinishItemBalance(ctx, job.EffectID, errors.New("offline")))
	list, err = st.RecentItemEffects(ctx, 2)
	require.NoError(t, err)
	require.Empty(t, list)
	setItemSQL(t, st, id, `UPDATE items SET animation_asset='changed',animation_target='center' WHERE id=$1`)
	require.NoError(t, st.FinishItemBalance(ctx, job.EffectID, nil))
	list, err = st.RecentItemEffects(ctx, 2)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, "use-art", list[0].AnimationAsset)
	require.Equal(t, "balance", list[0].Target)
	require.Equal(t, "0.10000000", list[0].Value)
	require.NoError(t, st.FinishItemBalance(ctx, job.EffectID, nil))
	receiveGameplayEvent(t, st, e)
	drainGameplayEvents(t, st)
	again, err := st.RecentItemEffects(ctx, 2)
	require.NoError(t, err)
	require.Equal(t, list, again)
	other, err := st.RecentItemEffects(ctx, 99999)
	require.NoError(t, err)
	require.Empty(t, other)
}

func TestPointsAndCreditAnimationsOnlyFollowSuccessfulEffects(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id, err := st.UpsertItem("animated-points", "Points", "", "grant_points", `{"points":3}`)
	require.NoError(t, err)
	configureUseAnimation(t, st, id)
	r := gameplayRule("point animation", 0)
	r.Action = store.EventAction{Kind: "item_effect", ItemID: id, Quantity: 1, ConsumeItem: true}
	saveGameplayRule(t, st, r)
	receiveGameplayEvent(t, st, gameplayEvent("no-stock-animation"))
	drainGameplayEvents(t, st)
	list, err := st.RecentItemEffects(ctx, 2)
	require.NoError(t, err)
	require.Empty(t, list)
	require.NoError(t, st.AddUserItems(2, id, 1))
	receiveGameplayEvent(t, st, gameplayEvent("points-animation"))
	drainGameplayEvents(t, st)
	list, err = st.RecentItemEffects(ctx, 2)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, "3", list[0].Value)
	creditID := creditRule(t, st, "animated-credit", "1", 100)
	configureUseAnimation(t, st, creditID)
	creditEvent(t, st, "animated-charge", "animated-charge", "0.2")
	drainGameplayEvents(t, st)
	job, err := st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.NotNil(t, job)
	list, err = st.RecentItemEffects(ctx, 2)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
	list, err = st.RecentItemEffects(ctx, 2)
	require.NoError(t, err)
	require.Len(t, list, 2)
	require.Equal(t, "usage_credit", list[1].Kind)
}
