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

func TestExhaustedAirdropKeepsEntryAndRecordsEmptySearchesWithNormalCosts(t *testing.T) {
	for _, capacity := range []int64{0, 1} {
		t.Run(fmt.Sprint(capacity), func(t *testing.T) {
			s := storetest.Open(t)
			ctx := context.Background()
			c, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {
				c.MaxParticipants = capacity
				c.MaxWinsPerUser = 3
				c.EntryCost = &lottery.AirdropEntryCost{Kind: "points", Quantity: 5}
				c.MaxSearchesPerUser = 1
				c.AllowExtraSearch = true
				c.ExtraSearchCost = &lottery.AirdropEntryCost{Kind: "points", Quantity: 10}
			})
			_, _, err := s.GrantPoints(2, 40, "test", "test", "empty-searches", "", nil)
			require.NoError(t, err)
			inviteEntry(t, s, run)
			for i := 1; i <= 3; i++ {
				entry, err := s.EnterAirdropWithUsage(ctx, 2, run, nil, fmt.Sprintf("enter-%d", i))
				require.NoError(t, err)
				require.Equal(t, i, entry.EntryCount)
				key := fmt.Sprintf("draw-%d", i)
				receipt, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, key)
				require.NoError(t, err)
				require.Equal(t, i == 1, receipt.Won)
				require.Equal(t, 1, receipt.Wins)
				require.Equal(t, i, receipt.DrawCount)
				replay, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, key)
				require.NoError(t, err)
				require.Equal(t, receipt, replay)
				require.NoError(t, s.DeclineAirdrop(ctx, 2, run))
				active, err := s.ActiveAirdrops(ctx, 2)
				require.NoError(t, err)
				require.Len(t, active, 1)
				available, err := s.AirdropAvailable(ctx, c, run, 2)
				require.NoError(t, err)
				require.True(t, available)
			}
			balance, err := s.GetPointsBalance(2)
			require.NoError(t, err)
			require.EqualValues(t, 15, balance.Balance)
			inventory, err := s.Inventory(ctx, 2, 1, 20)
			require.NoError(t, err)
			require.EqualValues(t, 1, inventory.TotalQuantity)
			require.Zero(t, *airdropStock(t, s, c.ID).Remaining)
		})
	}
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
