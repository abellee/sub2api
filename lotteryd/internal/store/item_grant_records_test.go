package store_test

import (
	"context"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store/storetest"
	"testing"
)

func TestItemGrantRecordsPaginateAllHistoryAndFilterCurrentAirdrop(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	id, err := st.UpsertItem("grant-history", "History", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	for range 21 {
		require.NoError(t, st.AddUserItems(2, id, 1))
	}
	first, err := st.ListItemGrantRecords(ctx, 1, 0)
	require.NoError(t, err)
	require.EqualValues(t, 21, first.Total)
	require.Len(t, first.Items, 20)
	second, err := st.ListItemGrantRecords(ctx, 2, 0)
	require.NoError(t, err)
	require.Len(t, second.Items, 1)
	require.Greater(t, first.Items[19].ID, second.Items[0].ID)
	// History survives expiry and stock consumption.
	tx, err := st.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE item_grants SET expires_at=NOW()-INTERVAL '1 day'; UPDATE user_items SET quantity=0`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	first, err = st.ListItemGrantRecords(ctx, 1, 0)
	require.NoError(t, err)
	require.EqualValues(t, 21, first.Total)
	c, run := weightedAirdrop(t, st, func(c *lottery.AirdropConfig) { c.MaxParticipants = 1 })
	receipt, err := st.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "history")
	require.NoError(t, err)
	filtered, err := st.ListItemGrantRecords(ctx, 1, c.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, filtered.Total)
	require.Equal(t, receipt.GrantID, filtered.Items[0].ID)
	// A previous run of the same daily config must not leak into this period.
	tx, err = st.Begin()
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE airdrop_runs SET day='2000-01-01' WHERE id=$1`, run)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	filtered, err = st.ListItemGrantRecords(ctx, 1, c.ID)
	require.NoError(t, err)
	require.Zero(t, filtered.Total)
}

func TestAirdropWinLimitEditsApplyToCurrentRunWithoutResettingStock(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	c, run := weightedAirdrop(t, st, func(c *lottery.AirdropConfig) { c.MaxParticipants = 1; c.Prizes[0].Stock = 3 })
	first, err := st.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "first")
	require.NoError(t, err)
	require.True(t, first.Won)
	before := airdropStock(t, st, c.ID)
	c.MaxWinsPerUser = 3
	_, err = st.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	require.Equal(t, before, airdropStock(t, st, c.ID))
	active, err := st.ActiveAirdrops(ctx, 2)
	require.NoError(t, err)
	require.Len(t, active, 1)
	require.Equal(t, 3, active[0].MaxWinsPerUser)
	second, err := st.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "second")
	require.NoError(t, err)
	require.True(t, second.Won)
	require.Equal(t, 2, second.Wins)
}
