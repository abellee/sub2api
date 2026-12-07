package app

import (
	"context"
	"encoding/json"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
	"testing"
	"time"
)

func TestExhaustedAirdropStaysVisibleAndAllowsReentryUntilClosing(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	now := time.Now().In(lottery.Beijing())
	item, err := s.UpsertItem("empty-drop", "Supply", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	c, err := s.SaveAirdrop(ctx, lottery.AirdropConfig{Name: "Empty drop", MaxParticipants: 1, MaxWinsPerUser: 3, Enabled: true, Mode: "once", Timing: "fixed", Date: now.Format("2006-01-02"), StartTime: "00:00", EndTime: "23:59", StaySeconds: 60, Prizes: []lottery.AirdropPrize{{ItemID: item, Name: "Supply", PrizeType: lottery.PrizeItem, Value: 1, Stock: 1}}})
	require.NoError(t, err)
	require.NoError(t, s.SyncAirdrops(ctx, now))
	tx, err := s.Begin()
	require.NoError(t, err)
	var run int64
	require.NoError(t, tx.QueryRow(`UPDATE airdrop_runs SET starts_at=clock_timestamp()-INTERVAL '1 second',ends_at=clock_timestamp()+INTERVAL '5 minutes' WHERE config_id=$1 RETURNING id`, c.ID).Scan(&run))
	require.NoError(t, tx.Commit())
	ap := New(s, nil, Config{})
	for _, key := range []string{"last-prize", "empty", "empty-again"} {
		active, err := ap.ActiveAirdrops(ctx, 2, "user2@example.test", nil)
		require.NoError(t, err)
		require.Len(t, active, 1)
		_, err = ap.EnterAirdrop(ctx, 2, run, "user2@example.test", nil, "enter-"+key)
		require.NoError(t, err)
		receipt, err := ap.ClaimAirdrop(ctx, 2, run, "user2@example.test", nil, key)
		require.NoError(t, err)
		require.Equal(t, key == "last-prize", receipt.Won)
		require.Equal(t, 1, receipt.Wins)
		require.NoError(t, s.DeclineAirdrop(ctx, 2, run))
	}
	require.NoError(t, s.CloseAirdrop(ctx, 2, run))
	active, err := ap.ActiveAirdrops(ctx, 2, "user2@example.test", nil)
	require.NoError(t, err)
	require.Empty(t, active)
	_, err = ap.EnterAirdrop(ctx, 2, run, "user2@example.test", nil, "closed")
	require.ErrorIs(t, err, store.ErrNotJoinable)
}

func TestAirdropItemReplayPreservesFixedHoursAndNeverGrantsTwice(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	now := time.Now().In(lottery.Beijing())
	item, err := s.UpsertItem("app-drop", "Supply", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	c, err := s.SaveAirdrop(ctx, lottery.AirdropConfig{Name: "Item drop", MaxParticipants: 1, Enabled: true, Mode: "once", Timing: "fixed", Date: now.Format("2006-01-02"), StartTime: "00:00", EndTime: "23:59", StaySeconds: 60, Prizes: []lottery.AirdropPrize{{ItemID: item, Name: "Supply", PrizeType: lottery.PrizeItem, Value: 1, Stock: 1}}})
	require.NoError(t, err)
	require.NoError(t, s.SyncAirdrops(ctx, now))
	tx, err := s.Begin()
	require.NoError(t, err)
	var run int64
	var starts, ends time.Time
	require.NoError(t, tx.QueryRow(`SELECT starts_at,ends_at FROM airdrop_runs WHERE config_id=$1`, c.ID).Scan(&starts, &ends))
	wantStart, wantEnd := c.Window(now)
	require.True(t, starts.Equal(wantStart))
	require.True(t, ends.Equal(wantEnd))
	require.NoError(t, tx.QueryRow(`UPDATE airdrop_runs SET starts_at=clock_timestamp()-INTERVAL '1 second',ends_at=clock_timestamp()+INTERVAL '1 minute' WHERE config_id=$1 RETURNING id`, c.ID).Scan(&run))
	require.NoError(t, tx.Commit())
	ap := New(s, nil, Config{})
	_, err = ap.EnterAirdrop(ctx, 2, run, "user2@example.test", nil)
	require.NoError(t, err)
	receipt, err := ap.ClaimAirdrop(ctx, 2, run, "user2@example.test", nil)
	require.NoError(t, err)
	require.True(t, receipt.Won)
	replay, err := ap.ClaimAirdrop(ctx, 2, run, "user2@example.test", nil)
	require.NoError(t, err)
	require.Equal(t, receipt.GrantID, replay.GrantID)
	inventory, err := s.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, inventory.TotalQuantity)
	ap.Cfg.DisableSettlement = true
	_, err = ap.ClaimAirdrop(ctx, 2, run, "user2@example.test", nil)
	require.ErrorIs(t, err, ErrSettlementDisabled)
}

func TestAirdropEligibleVisibilityDoesNotExposePrizeConfiguration(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	now := time.Now().In(lottery.Beijing())
	item, err := s.UpsertItem("app-drop", "Supply", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	_, err = s.SaveAirdrop(ctx, lottery.AirdropConfig{Name: "Eligible", Enabled: true, Mode: "once", Timing: "fixed", Date: now.Format("2006-01-02"), StartTime: "00:00", EndTime: "23:59", StaySeconds: 60, Visibility: lottery.Visibility{Mode: lottery.VisibilityEligible}, Conditions: []lottery.ConditionDef{{Dimension: lottery.DimensionPointsSpend, Threshold: 10, BonusMode: lottery.BonusNone}}, Prizes: []lottery.AirdropPrize{{ItemID: item, Name: "Supply", PrizeType: lottery.PrizeItem, Value: 1, Stock: 1}}})
	require.NoError(t, err)
	require.NoError(t, s.SyncAirdrops(ctx, now))
	ap := New(s, nil, Config{})
	list, err := ap.ActiveAirdrops(ctx, 2, "user2@example.test", nil)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.EqualValues(t, 10, list[0].NextEntryCost.Quantity)
	_, _, err = s.GrantPoints(2, 10, "test", "test", "eligibility", "", nil)
	require.NoError(t, err)
	list, err = ap.ActiveAirdrops(ctx, 2, "user2@example.test", nil)
	require.NoError(t, err)
	require.Len(t, list, 1)
	raw, err := json.Marshal(list)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "prizes")
	require.NotContains(t, string(raw), "conditions")
	require.NotContains(t, string(raw), "participant_count")
}

func TestDirectProbabilityDoesNotFetchOtherUsersToDraw(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	now := time.Now().In(lottery.Beijing())
	item, err := s.UpsertItem("direct-drop", "Supply", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	c, err := s.SaveAirdrop(ctx, lottery.AirdropConfig{Name: "Direct", Enabled: true, DrawMode: "probability", Mode: "once", Timing: "fixed", Date: now.Format("2006-01-02"), StartTime: "00:00", EndTime: "23:59", StaySeconds: 60, Prizes: []lottery.AirdropPrize{{ItemID: item, Name: "Supply", PrizeType: lottery.PrizeItem, Value: 1, Stock: 1, Probability: 1000000}}})
	require.NoError(t, err)
	require.NoError(t, s.SyncAirdrops(ctx, now))
	tx, err := s.Begin()
	require.NoError(t, err)
	var run int64
	require.NoError(t, tx.QueryRow(`UPDATE airdrop_runs SET starts_at=clock_timestamp()-INTERVAL '1 second',ends_at=clock_timestamp()+INTERVAL '5 minutes' WHERE config_id=$1 RETURNING id`, c.ID).Scan(&run))
	require.NoError(t, tx.Commit())
	ap := New(s, nil, Config{})
	_, err = ap.EnterAirdrop(ctx, 2, run, "user2@example.test", nil, "direct")
	require.NoError(t, err)
	receipt, err := ap.ClaimAirdrop(ctx, 2, run, "user2@example.test", nil, "draw")
	require.NoError(t, err)
	require.True(t, receipt.Won)
	active, err := ap.ActiveAirdrops(ctx, 2, "user2@example.test", nil)
	require.NoError(t, err)
	require.Len(t, active, 1)
}
