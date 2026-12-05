package store_test

import (
	"context"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
	"sync"
	"testing"
	"time"
)

func testAirdrop(t *testing.T, s *store.Store, probability int) (lottery.AirdropConfig, int64) {
	t.Helper()
	ctx := context.Background()
	item, err := s.UpsertItem("drop-item", "Drop item", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	now := time.Now().In(lottery.Beijing())
	c, err := s.SaveAirdrop(ctx, lottery.AirdropConfig{Name: "Drop", Enabled: true, Mode: "once", Date: now.Format("2006-01-02"), StartTime: "00:00", EndTime: "23:59", StaySeconds: 60, NotifyStart: []string{"browser", "group"}, NotifyEnd: []string{"group"}, Prizes: []lottery.AirdropPrize{{ItemID: item, Name: "untrusted", Quantity: 2, Probability: probability}}})
	require.NoError(t, err)
	require.Equal(t, "Drop item", c.Prizes[0].Name)
	require.NoError(t, s.SyncAirdrops(ctx, now))
	tx, err := s.Begin()
	require.NoError(t, err)
	var runID int64
	require.NoError(t, tx.QueryRow(`SELECT id FROM airdrop_runs WHERE config_id=$1`, c.ID).Scan(&runID))
	require.NoError(t, tx.Rollback())
	return c, runID
}
func makeAirdropActive(t *testing.T, s *store.Store, runID int64) {
	t.Helper()
	tx, err := s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_runs SET starts_at=clock_timestamp()-INTERVAL '1 second',ends_at=clock_timestamp()+INTERVAL '1 minute' WHERE id=$1`, runID)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
}
func TestAirdropPersistsRandomTimeAndStayDurationAcrossReschedules(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	c, runID := testAirdrop(t, s, 1000000)
	tx, err := s.Begin()
	require.NoError(t, err)
	var start, end time.Time
	require.NoError(t, tx.QueryRow(`SELECT starts_at,ends_at FROM airdrop_runs WHERE id=$1`, runID).Scan(&start, &end))
	require.NoError(t, tx.Rollback())
	require.Equal(t, time.Minute, end.Sub(start))
	require.NoError(t, s.SyncAirdrops(ctx, time.Now()))
	tx, err = s.Begin()
	require.NoError(t, err)
	var same time.Time
	require.NoError(t, tx.QueryRow(`SELECT starts_at FROM airdrop_runs WHERE id=$1`, runID).Scan(&same))
	require.True(t, start.Equal(same))
	require.NoError(t, tx.Rollback())
	makeAirdropActive(t, s, runID)
	c.Name = "Updated config"
	_, err = s.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	list, err := s.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, "Drop", list[0].Name)
	require.NoError(t, s.DeleteAirdrop(ctx, c.ID))
	list, err = s.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Empty(t, list)
}
func TestAirdropConcurrentClaimsGrantOneReceiptAndLateClaimsAreRejected(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	_, runID := testAirdrop(t, s, 1000000)
	makeAirdropActive(t, s, runID)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, e := s.ClaimAirdrop(ctx, 2, runID)
			if e == nil && (!result.Won || result.Quantity != 2) {
				t.Errorf("unexpected receipt: %+v", result)
			}
			errs <- e
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		require.NoError(t, e)
	}
	page, err := s.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 2, page.TotalQuantity)
	grants, err := s.RecentItemGrants(ctx, 2)
	require.NoError(t, err)
	require.Len(t, grants, 1)
	list, err := s.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Empty(t, list)
	// A prior result remains idempotent after expiration; an unclaimed run rejects late clicks.
	tx, err := s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_runs SET ends_at=clock_timestamp()-INTERVAL '1 second' WHERE id=$1`, runID)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	result, err := s.ClaimAirdrop(ctx, 2, runID)
	require.NoError(t, err)
	require.True(t, result.Won)
	_, second := testAirdrop(t, s, 1000000)
	tx, err = s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_runs SET starts_at=clock_timestamp()-INTERVAL '2 minutes',ends_at=clock_timestamp()-INTERVAL '1 second' WHERE id=$1`, second)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	_, err = s.ClaimAirdrop(ctx, 2, second)
	require.ErrorIs(t, err, store.ErrNotJoinable)
}
func TestAirdropMissIsFinalAndNotificationLeasesAreIndependent(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	_, runID := testAirdrop(t, s, 0)
	makeAirdropActive(t, s, runID)
	for range 2 {
		result, err := s.ClaimAirdrop(ctx, 2, runID)
		require.NoError(t, err)
		require.False(t, result.Won)
	}
	page, err := s.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Zero(t, page.TotalQuantity)
	list, err := s.DueAirdropNotifications(ctx, time.Now())
	require.NoError(t, err)
	require.Len(t, list, 2)
	for _, n := range list {
		ok, err := s.ClaimAirdropNotification(ctx, n)
		require.NoError(t, err)
		require.True(t, ok)
		again, err := s.ClaimAirdropNotification(ctx, n)
		require.NoError(t, err)
		require.False(t, again)
		require.NoError(t, s.FinishAirdropNotification(ctx, n, true))
	}
	tx, err := s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_runs SET ends_at=clock_timestamp()-INTERVAL '1 second' WHERE id=$1`, runID)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	list, err = s.DueAirdropNotifications(ctx, time.Now())
	require.NoError(t, err)
	require.Len(t, list, 3)
	require.Equal(t, "ended", list[2].Stage)
	require.Equal(t, "group", list[2].Channel)
}
