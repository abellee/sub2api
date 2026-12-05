package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
)

func TestInventoryDetailsExposeEffectivePartialCreditPropertiesAndScope(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id := creditRule(t, st, "detail-credit", "1", 100)
	creditEvent(t, st, "detail-partial", "detail-partial", "0.2")
	drainGameplayEvents(t, st)
	_, err := st.UpsertItem("detail-credit", "Credit", "Description", "usage_credit", `{"credit":"2","min_percent":25,"exhaust_percent":20}`)
	require.NoError(t, err)
	tx, err := st.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE items SET usage_scope='{"models":["neon"],"deduction_limit":{"duration":2,"unit":"hour","amount":"0.15"},"time_window":{"mode":"daily","start_time":"09:00","end_time":"18:00"}}' WHERE id=$1`, id)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	page, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	it := page.Items[0]
	require.Equal(t, "1.00000000", *it.InitialCredit)
	require.Equal(t, "0.80000000", *it.RemainingCredit)
	require.Equal(t, "1", it.Effect.Credit)
	require.Equal(t, 100, it.Effect.MinPercent)
	require.Equal(t, 10, it.Effect.ExhaustPercent)
	require.Equal(t, []string{"neon"}, it.UsageScope.Models)
	require.Equal(t, "0.15", it.UsageScope.DeductionLimit.Amount)
	require.EqualValues(t, 2, it.UsageScope.DeductionLimit.Duration)
	require.Equal(t, "09:00", it.UsageScope.TimeWindow.StartTime)
	raw, err := json.Marshal(it)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "params_json")
	require.NotContains(t, string(raw), "config")
	box, err := st.UpsertItem("detail-box", "Box", "", "grant_item", fmt.Sprintf(`{"item_id":%d,"quantity":2}`, id))
	require.NoError(t, err)
	require.NoError(t, st.AddUserItems(2, box, 1))
	page, err = st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Equal(t, "Credit", page.Items[0].Effect.ItemName)
	require.Equal(t, 2, page.Items[0].Effect.Quantity)
}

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

func TestInventorySeparatesAndStacksExhaustedUnitsWithoutCountingThemAsUsable(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id := creditRule(t, st, "shield", "1", 100)
	require.NoError(t, st.AddUserItems(2, id, 2))
	tx, err := st.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE items SET cover_asset='cover',expired_asset='expired',animation_asset='effect',general_animation_asset='general' WHERE id=$1`, id)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	creditEvent(t, st, "partial", "partial", "0.4")
	drainGameplayEvents(t, st)
	page, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, "0.60000000", *page.Items[0].RemainingCredit)
	require.False(t, page.Items[0].Expired)

	creditEvent(t, st, "exhaust-first", "first", "0.6")
	drainGameplayEvents(t, st)
	creditEvent(t, st, "exhaust-second", "second", "1")
	drainGameplayEvents(t, st)
	// Delivery and settlement retries must not add expired units again.
	creditEvent(t, st, "duplicate-exhaust", "second", "1")
	drainGameplayEvents(t, st)
	for {
		job, err := st.NextUsageCredit(ctx)
		require.NoError(t, err)
		if job == nil {
			break
		}
		require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
		require.NoError(t, st.FinishUsageCredit(ctx, job.EffectID, nil))
	}
	page, err = st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(2), page.Total)
	require.Equal(t, int64(1), page.TotalQuantity)
	require.Len(t, page.Items, 2)
	require.Equal(t, id, page.Items[0].ID)
	require.Equal(t, id, page.Items[1].ID)
	require.False(t, page.Items[0].Expired)
	require.Equal(t, 1, page.Items[0].Quantity)
	require.Equal(t, "1.00000000", *page.Items[0].RemainingCredit)
	require.True(t, page.Items[1].Expired)
	require.Equal(t, 2, page.Items[1].Quantity)
	require.Equal(t, "0.00000000", *page.Items[1].RemainingCredit)
	require.Equal(t, "expired", page.Items[1].ExpiredAsset)
	require.Equal(t, "effect", page.Items[1].AnimationAsset)
	require.Equal(t, "general", page.Items[0].GeneralAnimationAsset)
	second, err := st.Inventory(ctx, 2, 2, 1)
	require.NoError(t, err)
	require.Len(t, second.Items, 1)
	require.True(t, second.Items[0].Expired)
	require.Equal(t, int64(2), second.Total)
	other, err := st.Inventory(ctx, 3, 1, 20)
	require.NoError(t, err)
	require.Empty(t, other.Items)

	creditEvent(t, st, "exhaust-last", "last", "1")
	drainGameplayEvents(t, st)
	page, err = st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.True(t, page.Items[0].Expired)
	require.Equal(t, 3, page.Items[0].Quantity)
	require.Zero(t, page.TotalQuantity)
}

func TestInventoryRestoresHistoricalConsumedItemsButNotAdminDeletions(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id, err := st.UpsertItem("gift", "Gift", "", "", "{}")
	require.NoError(t, err)
	require.NoError(t, st.AddUserItems(2, id, 5))
	require.NoError(t, st.UseUserItem(2, id, 2, "test", "one", "", nil))
	require.NoError(t, st.UseUserItem(2, id, 1, "test", "two", "", nil))
	_, err = st.ChangeInventory(ctx, 2, 2, store.InventoryChange{RequestID: "12345678-1234-1234-1234-123456789007", ItemID: id, Operation: "delete", Quantity: 2})
	require.NoError(t, err)
	page, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.True(t, page.Items[0].Expired)
	require.Equal(t, 3, page.Items[0].Quantity)
	require.Nil(t, page.Items[0].RemainingCredit)
	require.Zero(t, page.TotalQuantity)
}

func TestDiscardExpiredInventoryIsConcurrentIdempotentAndPreservesHistory(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id, err := st.UpsertItem("gift", "Gift", "", "", "{}")
	require.NoError(t, err)
	require.NoError(t, st.AddUserItems(2, id, 5))
	c := store.InventoryDiscard{RequestID: "12345678-1234-1234-1234-123456789010", ItemID: id, Quantity: 3}
	_, err = st.DiscardInventory(ctx, 2, c)
	require.ErrorIs(t, err, store.ErrInsufficientItem)
	require.NoError(t, st.UseUserItem(2, id, 3, "test", "expired", "", nil))
	var wg sync.WaitGroup
	errs, applied := make(chan error, 8), make(chan bool, 8)
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); ok, err := st.DiscardInventory(ctx, 2, c); errs <- err; applied <- ok }()
	}
	wg.Wait()
	close(errs)
	close(applied)
	for err := range errs {
		require.NoError(t, err)
	}
	count := 0
	for ok := range applied {
		if ok {
			count++
		}
	}
	require.Equal(t, 1, count)
	page, err := st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.False(t, page.Items[0].Expired)
	require.Equal(t, int64(2), page.TotalQuantity)
	conflict := c
	conflict.Quantity = 2
	_, err = st.DiscardInventory(ctx, 2, conflict)
	require.ErrorIs(t, err, store.ErrInventoryConflict)
	_, err = st.DiscardInventory(ctx, 3, c)
	require.ErrorIs(t, err, store.ErrInsufficientItem)

	// New expiration is visible, and retrying the previous discard cannot hide it.
	require.NoError(t, st.UseUserItem(2, id, 1, "test", "new-expired", "", nil))
	ok, err := st.DiscardInventory(ctx, 2, c)
	require.NoError(t, err)
	require.False(t, ok)
	page, err = st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Len(t, page.Items, 2)
	require.True(t, page.Items[1].Expired)
	require.Equal(t, 1, page.Items[1].Quantity)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := st.DiscardInventory(ctx, 2, store.InventoryDiscard{RequestID: fmt.Sprintf("12345678-1234-1234-1234-12345678902%d", i), ItemID: id, Quantity: 1})
			if err != nil && !errors.Is(err, store.ErrInsufficientItem) {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	page, err = st.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, int64(1), page.Total)
	require.Equal(t, int64(1), page.TotalQuantity)
	tx, err := st.Begin()
	require.NoError(t, err)
	var consumed, discarded int64
	require.NoError(t, tx.QueryRow(`SELECT SUM(quantity) FROM item_usage_records WHERE user_id=2 AND item_id=$1`, id).Scan(&consumed))
	require.NoError(t, tx.QueryRow(`SELECT SUM(quantity) FROM inventory_discards WHERE user_id=2 AND item_id=$1`, id).Scan(&discarded))
	require.Equal(t, int64(4), consumed)
	require.Equal(t, consumed, discarded)
	require.NoError(t, tx.Rollback())
	for _, quantity := range []int64{0, -1, 9007199254740992} {
		c.Quantity = quantity
		_, err = st.DiscardInventory(ctx, 2, c)
		require.ErrorIs(t, err, store.ErrInvalidShopData)
	}
}
