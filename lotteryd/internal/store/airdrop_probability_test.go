package store_test

import (
	"context"
	"fmt"
	"github.com/stretchr/testify/require"
	"lotteryd/internal/lottery"
	"lotteryd/internal/store/storetest"
	"sync"
	"testing"
)

func TestDirectProbabilityEditsApplyNowWithoutResettingStockOrSearches(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	c, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) { c.MaxWinsPerUser = 10; c.Prizes[0].Stock = 2 })
	c.DrawMode = "probability"
	c.Prizes[0].Probability = 0
	_, err := s.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	miss, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "zero")
	require.NoError(t, err)
	require.False(t, miss.Won)
	c.Prizes[0].Probability = 1000000
	c.Prizes[0].Stock = 100
	_, err = s.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	// Other eligible users and their weights cannot dilute an explicit 100% chance.
	win, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, []lottery.Participant{{UserID: 2, Weight: 1}, {UserID: 3, Weight: 1e100}}, "one")
	require.NoError(t, err)
	require.True(t, win.Won)
	_, err = s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "one")
	require.NoError(t, err)
	summary := airdropStock(t, s, c.ID)
	require.EqualValues(t, 2, *summary.Total)
	require.EqualValues(t, 1, *summary.Remaining)
	require.EqualValues(t, 2, summary.Searches)
	c.Prizes[0].Probability = 0
	_, err = s.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	miss, err = s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "zero-again")
	require.NoError(t, err)
	require.False(t, miss.Won)
	c.Prizes[0].Probability = 1000000
	_, err = s.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	win, err = s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "two")
	require.NoError(t, err)
	require.True(t, win.Won)
	miss, err = s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "sold-out")
	require.NoError(t, err)
	require.False(t, miss.Won)
	summary = airdropStock(t, s, c.ID)
	require.Zero(t, *summary.Remaining)
	require.EqualValues(t, 5, summary.Searches)
}

func TestDirectProbabilityCannotOverissueStockWithConcurrentSearches(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	_, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {
		c.DrawMode = "probability"
		c.Prizes[0].Probability = 1000000
		c.Prizes[0].Stock = 2
	})
	var wg sync.WaitGroup
	for uid := int64(2); uid < 14; uid++ {
		wg.Add(1)
		go func(uid int64) {
			defer wg.Done()
			_, err := s.ClaimAirdropAttempt(ctx, uid, run, nil, nil, fmt.Sprint(uid))
			if err != nil {
				t.Error(err)
			}
		}(uid)
	}
	wg.Wait()
	list, err := s.ListAdminAirdrops(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 2, list[0].StockSummary.Awarded)
	require.EqualValues(t, 12, list[0].StockSummary.Searches)
}
