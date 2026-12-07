package store_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store/storetest"
)

func TestAirdropParticipantsCountCommittedSearchesIncludingEmptyAndReplay(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	c, run := weightedAirdrop(t, st, func(c *lottery.AirdropConfig) { c.MaxParticipants = 1 })
	_, _, _, err := st.InviteAirdrop(ctx, 3, run)
	require.NoError(t, err)
	_, err = st.EnterAirdrop(ctx, 3, run)
	require.NoError(t, err)
	first, err := st.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "first")
	require.NoError(t, err)
	require.True(t, first.Won)
	_, err = st.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "first")
	require.NoError(t, err)
	empty, err := st.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "second")
	require.NoError(t, err)
	require.False(t, empty.Won)
	participants, err := st.ListAirdropParticipants(ctx, c.ID, 1)
	require.NoError(t, err)
	require.EqualValues(t, 1, participants.Total)
	require.Len(t, participants.Items, 1)
	require.EqualValues(t, 2, participants.Items[0].UserID)
	require.EqualValues(t, 2, participants.Items[0].SearchCount)
	require.EqualValues(t, 1, participants.Items[0].WinCount)
	// Daily history and other configs must not leak into this card's current period.
	tx, err := st.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_runs SET day='2000-01-01' WHERE id=$1`, run)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	participants, err = st.ListAirdropParticipants(ctx, c.ID, 1)
	require.NoError(t, err)
	require.Zero(t, participants.Total)
	require.Empty(t, participants.Items)
}

func TestAirdropParticipantsPaginateUsersAndSortSearchCounts(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	c, run := weightedAirdrop(t, st, func(*lottery.AirdropConfig) {})
	tx, err := st.Begin()
	require.NoError(t, err)
	for uid := int64(2); uid <= 22; uid++ {
		_, err = tx.Exec(`INSERT INTO airdrop_claims(run_id,user_id,attempt_id,result) VALUES($1,$2,'first','{"won":false}')`, run, uid)
		require.NoError(t, err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		_, err = tx.Exec(`INSERT INTO airdrop_claims(run_id,user_id,attempt_id,result) VALUES($1,22,$2,'{"won":true,"quantity":10}')`, run, fmt.Sprintf("extra-%d", attempt))
		require.NoError(t, err)
	}
	require.NoError(t, tx.Commit())
	page, err := st.ListAirdropParticipants(ctx, c.ID, 1)
	require.NoError(t, err)
	require.EqualValues(t, 21, page.Total)
	require.Equal(t, 20, page.PageSize)
	require.Len(t, page.Items, 20)
	require.EqualValues(t, 22, page.Items[0].UserID)
	require.EqualValues(t, 3, page.Items[0].SearchCount)
	require.EqualValues(t, 2, page.Items[0].WinCount, "winning ten items still counts as one win")
	second, err := st.ListAirdropParticipants(ctx, c.ID, 2)
	require.NoError(t, err)
	require.Len(t, second.Items, 1)
	require.EqualValues(t, 21, second.Items[0].UserID)
	_, otherRun := weightedAirdrop(t, st, func(*lottery.AirdropConfig) {})
	require.NotEqual(t, run, otherRun)
	page, err = st.ListAirdropParticipants(ctx, c.ID, 1)
	require.NoError(t, err)
	require.EqualValues(t, 21, page.Total)
}
