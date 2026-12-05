package store_test

import (
	"context"
	"fmt"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store"
	"lotteryd/internal/store/storetest"
	"testing"
	"time"
)

func TestAirdropInvitationRefreshEntryPostponeAndClosing(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	_, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {})
	tx, err := s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_runs SET ends_at=clock_timestamp()+INTERVAL '5 minutes' WHERE id=$1`, run)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	first, entered, minimized, err := s.InviteAirdrop(ctx, 2, run)
	require.NoError(t, err)
	require.Nil(t, entered)
	require.False(t, minimized)
	require.InDelta(t, 300, time.Until(first).Seconds(), 2)
	same, _, _, err := s.InviteAirdrop(ctx, 2, run)
	require.NoError(t, err)
	require.True(t, same.Equal(first))
	require.ErrorIs(t, s.RequireAirdropEntry(ctx, 2, run), store.ErrNotJoinable)
	for range 3 {
		_, err = s.EnterAirdrop(ctx, 2, run)
		require.NoError(t, err)
		require.NoError(t, s.RequireAirdropEntry(ctx, 2, run))
		require.NoError(t, s.DeclineAirdrop(ctx, 2, run))
		_, entered, minimized, err = s.InviteAirdrop(ctx, 2, run)
		require.NoError(t, err)
		require.Nil(t, entered)
		require.True(t, minimized)
		require.ErrorIs(t, s.RequireAirdropEntry(ctx, 2, run), store.ErrNotJoinable)
	}
	tx, err = s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_visits SET invite_deadline=clock_timestamp()-INTERVAL '1 second' WHERE run_id=$1`, run)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	_, _, _, err = s.InviteAirdrop(ctx, 2, run)
	require.NoError(t, err)
	_, err = s.EnterAirdrop(ctx, 2, run)
	require.NoError(t, err)
	tx, err = s.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_runs SET ends_at=clock_timestamp()-INTERVAL '1 second' WHERE id=$1`, run)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	_, _, _, err = s.InviteAirdrop(ctx, 2, run)
	require.ErrorIs(t, err, store.ErrNotJoinable)
	_, err = s.EnterAirdrop(ctx, 2, run)
	require.ErrorIs(t, err, store.ErrNotJoinable)
}

func TestUnlimitedAirdropDrawsAmongCandidatesInsteadOfGivingFirstClickTheStock(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	_, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {})
	// The draw plan always awards this stock to the positive-weight candidate.
	candidates := []lottery.Participant{{UserID: 2, Weight: 1}, {UserID: 3, Weight: 1e100}}
	for _, key := range []string{"first-miss", "second-miss"} {
		receipt, err := s.ClaimAirdropAttempt(ctx, 2, run, &lottery.UserUsage{UserID: 2}, candidates, key)
		require.NoError(t, err)
		require.False(t, receipt.Won)
	}
	// Missing twice neither consumes the stock nor removes this user's next chance.
	active, err := s.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Len(t, active, 1)
	available, err := s.AirdropAvailable(ctx, active[0].Config, run, 2)
	require.NoError(t, err)
	require.True(t, available)
}

func TestExhaustedAirdropDoesNotChargePointsOrConsumeAnAttempt(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	_, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {
		c.Conditions = []lottery.ConditionDef{{Dimension: lottery.DimensionPointsSpend, Threshold: 10, BonusMode: lottery.BonusNone}}
	})
	for _, uid := range []int64{2, 3} {
		_, _, err := s.GrantPoints(uid, 20, "test", "test", fmt.Sprint(uid), "", nil)
		require.NoError(t, err)
	}
	points := int64(20)
	receipt, err := s.ClaimAirdrop(ctx, 2, run, &lottery.UserUsage{UserID: 2, PointsBalance: &points})
	require.NoError(t, err)
	require.True(t, receipt.Won)
	_, err = s.ClaimAirdrop(ctx, 3, run, &lottery.UserUsage{UserID: 3, PointsBalance: &points})
	require.ErrorIs(t, err, store.ErrAirdropExhausted)
	balance, err := s.GetPointsBalance(3)
	require.NoError(t, err)
	require.EqualValues(t, 20, balance.Balance)
	replay, err := s.AirdropReceipt(ctx, 3, run)
	require.NoError(t, err)
	require.Nil(t, replay)
}

func TestAirdropCloseIsFinalForCurrentUserAndRun(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	_, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) { c.Prizes[0].Stock = 5 })
	_, _, _, err := s.InviteAirdrop(ctx, 2, run)
	require.NoError(t, err)
	_, err = s.EnterAirdrop(ctx, 2, run)
	require.NoError(t, err)
	require.NoError(t, s.CloseAirdrop(ctx, 2, run))
	require.NoError(t, s.CloseAirdrop(ctx, 2, run))
	require.NoError(t, s.DeclineAirdrop(ctx, 2, run))
	_, _, _, err = s.InviteAirdrop(ctx, 2, run)
	require.ErrorIs(t, err, store.ErrNotJoinable)
	_, err = s.EnterAirdrop(ctx, 2, run)
	require.ErrorIs(t, err, store.ErrNotJoinable)
	require.ErrorIs(t, s.RequireAirdropEntry(ctx, 2, run), store.ErrNotJoinable)
	_, err = s.ClaimAirdropAttempt(ctx, 2, run, &lottery.UserUsage{UserID: 2}, nil, "closed")
	require.ErrorIs(t, err, store.ErrNotJoinable)
	active, err := s.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Empty(t, active)
	active, err = s.ActiveAirdrops(ctx, 3)
	require.NoError(t, err)
	require.Len(t, active, 1)
	_, next := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {})
	_, _, _, err = s.InviteAirdrop(ctx, 2, next)
	require.NoError(t, err)
	_, err = s.EnterAirdrop(ctx, 2, next)
	require.NoError(t, err)
	page, err := s.Inventory(ctx, 2, 1, 20)
	require.NoError(t, err)
	require.Zero(t, page.TotalQuantity)
}
