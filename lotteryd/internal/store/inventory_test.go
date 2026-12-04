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

func TestInventoryAdminChangesAreAtomicIdempotentAndAuditLogged(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id, err := st.UpsertItem("gift", "Gift", "Description", "", "{}")
	require.NoError(t, err)
	change := store.InventoryChange{RequestID: "12345678-1234-1234-1234-123456789001", ItemID: id, Quantity: 5, Operation: "grant"}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := st.ChangeInventory(ctx, 2, 2, change); errs <- err }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	page, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(5), page.TotalQuantity)
	require.Len(t, page.Items, 1)
	require.Equal(t, "Gift", page.Items[0].Name)
	require.Equal(t, 5, page.Items[0].Quantity)
	conflict := change
	conflict.Quantity = 6
	_, err = st.ChangeInventory(ctx, 2, 2, conflict)
	require.ErrorIs(t, err, store.ErrInventoryConflict)
	change.RequestID = "12345678-1234-1234-1234-123456789002"
	change.Operation = "delete"
	change.Quantity = 6
	_, err = st.ChangeInventory(ctx, 2, 2, change)
	require.ErrorIs(t, err, store.ErrInsufficientItem)
	change.Quantity = 2
	applied, err := st.ChangeInventory(ctx, 2, 2, change)
	require.NoError(t, err)
	require.True(t, applied)
	applied, err = st.ChangeInventory(ctx, 2, 2, change)
	require.NoError(t, err)
	require.False(t, applied)
	page, err = st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(3), page.TotalQuantity)
	tx, err := st.Begin()
	require.NoError(t, err)
	var logs int
	require.NoError(t, tx.QueryRow(`SELECT COUNT(*) FROM inventory_admin_changes WHERE user_id=2 AND admin_id=2`).Scan(&logs))
	require.Equal(t, 2, logs)
	_, err = tx.Exec(`UPDATE items SET status='disabled' WHERE id=$1`, id)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	change.RequestID = "12345678-1234-1234-1234-123456789003"
	change.Operation = "grant"
	_, err = st.ChangeInventory(ctx, 2, 2, change)
	require.ErrorIs(t, err, store.ErrInvalidShopData)
	change.Operation = "delete"
	change.Quantity = 3
	_, err = st.ChangeInventory(ctx, 2, 2, change)
	require.NoError(t, err)
	page, err = st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Empty(t, page.Items)
	require.Zero(t, page.Total)
}

func TestInventoryDeletionPreservesUsedCreditAndPendingSettlement(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id := creditRule(t, st, "credit", "1", 100)
	require.NoError(t, st.AddUserItems(2, id, 2))
	creditEvent(t, st, "pending-credit", "request", "0.2")
	drainGameplayEvents(t, st)
	page, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, "0.80000000", *page.Items[0].RemainingCredit)
	c := store.InventoryChange{RequestID: "12345678-1234-1234-1234-123456789004", ItemID: id, Quantity: 2, Operation: "delete"}
	_, err = st.ChangeInventory(ctx, 2, 2, c)
	require.NoError(t, err)
	page, err = st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 1, page.Items[0].Quantity)
	require.Equal(t, "0.80000000", *page.Items[0].RemainingCredit)
	c.RequestID = "12345678-1234-1234-1234-123456789005"
	c.Quantity = 1
	_, err = st.ChangeInventory(ctx, 2, 2, c)
	require.NoError(t, err)
	r, err := st.NextUsageCredit(ctx)
	require.NoError(t, err)
	require.NotNil(t, r)
	require.Equal(t, "0.20000000", r.Amount)
	require.NoError(t, st.FinishUsageCredit(ctx, r.EffectID, nil))
	c.RequestID = "12345678-1234-1234-1234-123456789006"
	c.Operation = "grant"
	_, err = st.ChangeInventory(ctx, 2, 2, c)
	require.NoError(t, err)
	page, err = st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Equal(t, "1.00000000", *page.Items[0].RemainingCredit)
}

func TestInventoryPaginationAndMutationValidation(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	for i := range 23 {
		id, err := st.UpsertItem(fmt.Sprintf("gift%d", i), "gift", "", "", "{}")
		require.NoError(t, err)
		require.NoError(t, st.AddUserItems(2, id, 1))
	}
	first, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Len(t, first.Items, 20)
	require.Equal(t, int64(23), first.Total)
	last, err := st.Inventory(ctx, 2, 2, 20)
	require.NoError(t, err)
	require.Len(t, last.Items, 3)
	require.NotEqual(t, first.Items[0].ID, last.Items[0].ID)
	for _, c := range []store.InventoryChange{{ItemID: 1, Quantity: 0}, {ItemID: 1, Quantity: 1000001}, {ItemID: 1, Quantity: 1, Operation: "use"}} {
		_, err = st.ChangeInventory(ctx, 2, 2, c)
		require.Error(t, err)
	}
	_, err = st.Inventory(ctx, 2, 0, 20)
	require.Error(t, err)
}
