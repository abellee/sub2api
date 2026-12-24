package store_test

import (
	"context"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAirdropPreviewKeepsRandomArrivalAndCancelsObsoleteNotifications(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	item, err := s.UpsertItem("preview-drop", "Supply", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	start := time.Now().In(lottery.Beijing()).Add(2 * time.Hour).Truncate(time.Minute)
	c := lottery.AirdropConfig{Name: "Daily", Enabled: true, Mode: "daily", Timing: "random", StartTime: start.Format("15:04"), EndTime: start.Add(time.Hour).Format("15:04"), StaySeconds: 60, NotifyPreview: []string{"browser", "group"}, NotifyStart: []string{"browser"}, Prizes: []lottery.AirdropPrize{{ItemID: item, Quantity: 1}}}
	save := func() { t.Helper(); c, err = s.SaveAirdrop(ctx, c); require.NoError(t, err) }
	due := func(count int) []store.AirdropNotification {
		t.Helper()
		list, e := s.DueAirdropNotifications(ctx, time.Now())
		require.NoError(t, e)
		require.Len(t, list, count)
		return list
	}
	save()
	list := due(2)
	run := list[0].Run
	require.Equal(t, run.ID, list[1].Run.ID)
	require.True(t, !run.StartsAt.Before(start) && run.StartsAt.Before(start.Add(time.Hour)))
	require.ElementsMatch(t, []string{"browser", "group"}, []string{list[0].Channel, list[1].Channel})
	for _, n := range list {
		require.Equal(t, "preview", n.Stage)
		ok, e := s.ClaimAirdropNotification(ctx, n)
		require.NoError(t, e)
		require.True(t, ok)
		require.NoError(t, s.FinishAirdropNotification(ctx, n, n.Channel == "group"))
	}
	c.Name = "Renamed"
	save()
	require.NoError(t, s.SyncAirdrops(ctx, time.Now()))
	due(0)
	tx, err := s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_push_log SET available_at=now()`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	retry := due(1)[0]
	require.Equal(t, "browser", retry.Channel)
	require.Equal(t, "Renamed", retry.Run.Name)
	require.Equal(t, run.ID, retry.Run.ID)
	require.Equal(t, run.StartsAt, retry.Run.StartsAt)
	c.StartTime = start.Add(10 * time.Minute).Format("15:04")
	save()
	ok, err := s.ClaimAirdropNotification(ctx, retry)
	require.NoError(t, err)
	require.False(t, ok)
	require.NotEqual(t, run.ID, due(2)[0].Run.ID)
	c.Enabled = false
	save()
	due(0)
	c.Enabled = true
	save()
	pending := due(2)[0]
	makeAirdropActive(t, s, pending.Run.ID)
	ok, err = s.ClaimAirdropNotification(ctx, pending)
	require.NoError(t, err)
	require.False(t, ok)
	require.Equal(t, "started", due(1)[0].Stage)
	c.ID = 0
	save()
	due(3)
	require.NoError(t, s.DeleteAirdrop(ctx, c.ID))
	due(1)
}

func TestTargetedAirdropFiltersListsClaimsAndPreservesUploadedImage(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	item, err := s.UpsertItem("target-supply", "Resource", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	assetID := strings.Repeat("a", 64)
	require.NoError(t, s.SavePointsAsset(store.PointsAsset{ID: assetID, Kind: "image", MIME: "image/png", Data: []byte("test image")}, 2))
	c := lottery.AirdropConfig{Name: "Target supply", Enabled: true, Effect: "military", Audience: "users", UserIDs: []int64{2}, LidImageAsset: assetID, Mode: "once", Date: time.Now().In(lottery.Beijing()).Format("2006-01-02"), StartTime: "00:00", EndTime: "23:59", StaySeconds: 60, NotifyStart: []string{"browser"}, Prizes: []lottery.AirdropPrize{{ItemID: item, Quantity: 1, Probability: 1000000}}}
	c, err = s.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	require.NoError(t, s.SyncAirdrops(ctx, time.Now()))
	readRun := func(configID int64) int64 {
		tx, e := s.Begin()
		require.NoError(t, e)
		defer tx.Rollback()
		var id int64
		require.NoError(t, tx.QueryRow(`SELECT id FROM airdrop_runs WHERE config_id=$1`, configID).Scan(&id))
		return id
	}
	runID := readRun(c.ID)
	makeAirdropActive(t, s, runID)
	list, err := s.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, assetID, list[0].LidImageAsset)
	c.ID = 0
	c.UserIDs = []int64{999}
	c, err = s.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	require.NoError(t, s.SyncAirdrops(ctx, time.Now()))
	otherRun := readRun(c.ID)
	makeAirdropActive(t, s, otherRun)
	list, err = s.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, runID, list[0].ID)
	all, err := s.ActiveAirdrops(ctx, 0)
	require.NoError(t, err)
	require.Len(t, all, 2)
	_, err = s.ClaimAirdrop(ctx, 2, otherRun)
	require.ErrorIs(t, err, store.ErrNotJoinable)
	page, err := s.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Zero(t, page.TotalQuantity)
	receipt, err := s.ClaimAirdrop(ctx, 2, runID)
	require.NoError(t, err)
	require.True(t, receipt.Won)
	require.Positive(t, receipt.GrantID)
	grants, err := s.RecentItemGrants(ctx, 2)
	require.NoError(t, err)
	require.Len(t, grants, 1)
	require.Equal(t, grants[0].ID, receipt.GrantID)
	replay, err := s.ClaimAirdrop(ctx, 2, runID)
	require.NoError(t, err)
	require.Equal(t, receipt.GrantID, replay.GrantID)
	c.LidImageAsset = strings.Repeat("b", 64)
	_, err = s.SaveAirdrop(ctx, c)
	require.Error(t, err)
}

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
	c.Effect = "military"
	_, err = s.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	list, err := s.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, "Drop", list[0].Name)
	// Older effect IDs are normalized when saving.
	require.Equal(t, "military", list[0].Effect)
	configs, err := s.ListAirdrops(ctx)
	require.NoError(t, err)
	require.Equal(t, "military", configs[0].Effect)
	tx, err = s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_runs SET snapshot=jsonb_set(snapshot,'{effect}','"military"') WHERE id=$1`, runID)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	list, err = s.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Equal(t, "military", list[0].Effect)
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
	require.Len(t, list, 1)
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
