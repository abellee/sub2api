package store_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
)

func TestItemGrantReceiptsCommitWithInventoryAndPreserveEventDeduplication(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id, err := st.UpsertItem("receipt", "Shield", "Description", "usage_credit", `{"credit":"1","min_percent":10,"exhaust_percent":5}`)
	require.NoError(t, err)
	datedGrant(t, st, id, 2, 1, "hour", "receipt-event")
	grants, err := st.RecentItemGrants(ctx, 2)
	require.NoError(t, err)
	require.Len(t, grants, 1)
	require.Equal(t, 2, grants[0].Quantity)
	require.NotNil(t, grants[0].ExpiresAt)
	require.WithinDuration(t, time.Now().Add(time.Hour), *grants[0].ExpiresAt, 2*time.Second)
	require.Equal(t, &store.ItemGrantEffect{Kind: "usage_credit", Credit: "1", MinPercent: 10, ExhaustPercent: 5}, grants[0].Effect)
	select {
	case <-st.ItemGrantChanges():
	default:
		t.Fatal("committed event grant did not wake the socket loop")
	}
	// Retrying a completed event cannot create a second receipt.
	receiveGameplayEvent(t, st, gameplayEvent("receipt-event"))
	drainGameplayEvents(t, st)
	change := store.InventoryChange{RequestID: "12345678-1234-1234-1234-123456789081", ItemID: id, Quantity: 1, Operation: "grant"}
	for range 2 {
		_, err = st.ChangeInventory(ctx, 2, 2, change)
		require.NoError(t, err)
	}
	require.NoError(t, st.AddUserItems(2, id, 3))
	grants, err = st.RecentItemGrants(ctx, 2)
	require.NoError(t, err)
	require.Len(t, grants, 3)
	require.Equal(t, []int{2, 1, 3}, []int{grants[0].Quantity, grants[1].Quantity, grants[2].Quantity})
	other, err := st.RecentItemGrants(ctx, 0)
	require.NoError(t, err)
	require.Empty(t, other)
	// No stock or notification survives when recording the receipt fails.
	tx, err := st.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`ALTER TABLE item_grants ADD CONSTRAINT test_reject_grant CHECK(quantity<4)`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	require.Error(t, st.AddUserItems(2, id, 4))
	page, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 6, page.TotalQuantity)
}

func TestRecentItemGrantsExcludeOldAndExpiredAndDescribeRewardEffects(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id, err := st.UpsertItem("points-receipt", "Points card", "", "grant_points", `{"points":20}`)
	require.NoError(t, err)
	require.NoError(t, st.AddUserItems(2, id, 1))
	datedGrant(t, st, id, 1, 1, "minute", "expired-receipt")
	tx, err := st.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE item_grants SET created_at=NOW()-INTERVAL '16 minutes' WHERE expires_at IS NULL;
 UPDATE item_grants SET expires_at=NOW()-INTERVAL '1 second' WHERE expires_at IS NOT NULL`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	grants, err := st.RecentItemGrants(ctx, 2)
	require.NoError(t, err)
	require.Empty(t, grants)
	require.NoError(t, st.AddUserItems(2, id, 1))
	grants, err = st.RecentItemGrants(ctx, 2)
	require.NoError(t, err)
	require.EqualValues(t, 20, grants[0].Effect.Points)
	box, err := st.UpsertItem("box-receipt", "Box", "", "grant_item", `{"item_id":`+strconv.FormatInt(id, 10)+`,"quantity":3}`)
	require.NoError(t, err)
	require.NoError(t, st.AddUserItems(2, box, 1))
	grants, err = st.RecentItemGrants(ctx, 2)
	require.NoError(t, err)
	require.Len(t, grants, 2)
	require.Equal(t, "Points card", grants[1].Effect.ItemName)
	require.Equal(t, 3, grants[1].Effect.Quantity)
}
