package store_test

import (
	"context"
	"encoding/json"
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

func TestOverlappingProbabilityPriorityStockAndWinLimit(t *testing.T) {
	for _, limit := range []int{2, 10} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			s := storetest.Open(t)
			ctx := context.Background()
			secondItem, err := s.UpsertItem("overlap-second", "Second", "", "grant_points", `{"points":1}`)
			require.NoError(t, err)
			c, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {
				c.DrawMode, c.MaxWinsPerUser = "probability", limit
				c.Prizes[0].Probability, c.Prizes[0].Stock = 1000000, 1
				c.Prizes = append(c.Prizes, lottery.AirdropPrize{ItemID: secondItem, Name: "Second", PrizeType: lottery.PrizeItem, Value: 1, Stock: 2, Probability: 1000000})
			})
			for i := 0; i < 6; i++ {
				key := fmt.Sprint(i)
				claim, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, key)
				require.NoError(t, err)
				require.Equal(t, i < min(limit, 3), claim.Won)
				if claim.Won {
					want := secondItem
					if i == 0 {
						want = c.Prizes[0].ItemID
					}
					require.Equal(t, want, claim.ItemID)
				}
				replay, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, key)
				require.NoError(t, err)
				require.Equal(t, claim, replay)
			}
			stock := airdropStock(t, s, c.ID)
			require.EqualValues(t, min(limit, 3), stock.Awarded)
			require.EqualValues(t, 3-min(limit, 3), *stock.Remaining)
			require.EqualValues(t, 6, stock.Searches)
		})
	}
}

func TestRepeatWinDecayIsPerUserPrizeAndRun(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	secondItem, err := s.UpsertItem("decay-second", "Second", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	c, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {
		c.DrawMode = "probability"
		c.RepeatWinDecayPercent = 100
		c.MaxWinsPerUser = 20
		c.Prizes[0].Probability, c.Prizes[0].Stock = 1000000, 20
		c.Prizes = append(c.Prizes, lottery.AirdropPrize{ItemID: secondItem, Name: "Second", PrizeType: lottery.PrizeItem, Value: 1, Stock: 20})
	})
	first, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "first")
	require.NoError(t, err)
	require.True(t, first.Won)
	replay, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "first")
	require.NoError(t, err)
	require.Equal(t, first, replay)
	miss, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "repeat")
	require.NoError(t, err)
	require.False(t, miss.Won)
	other, err := s.ClaimAirdropAttempt(ctx, 3, run, nil, nil, "other-user")
	require.NoError(t, err)
	require.True(t, other.Won)

	// A win on the first prize must not reduce this user's chance on the second.
	c.Prizes[0].Probability, c.Prizes[1].Probability = 0, 1000000
	_, err = s.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	second, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "second-prize")
	require.NoError(t, err)
	require.True(t, second.Won)
	require.Equal(t, secondItem, second.ItemID)
	miss, err = s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "second-repeat")
	require.NoError(t, err)
	require.False(t, miss.Won)

	raw, err := json.Marshal(c)
	require.NoError(t, err)
	tx, err := s.Begin()
	require.NoError(t, err)
	var nextRun int64
	require.NoError(t, tx.QueryRow(`INSERT INTO airdrop_runs(config_id,day,starts_at,ends_at,snapshot) VALUES($1,'2000-01-01',clock_timestamp()-INTERVAL '1 minute',clock_timestamp()+INTERVAL '1 hour',$2) RETURNING id`, c.ID, raw).Scan(&nextRun))
	require.NoError(t, tx.Commit())
	fresh, err := s.ClaimAirdropAttempt(ctx, 2, nextRun, nil, nil, "new-run")
	require.NoError(t, err)
	require.True(t, fresh.Won)

	// Editing the decay applies to the running snapshot without clearing history.
	c.RepeatWinDecayPercent = 0
	_, err = s.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	disabled, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "disabled")
	require.NoError(t, err)
	require.True(t, disabled.Won)
	c.RepeatWinDecayPercent = 100
	_, err = s.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	miss, err = s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, "enabled-again")
	require.NoError(t, err)
	require.False(t, miss.Won)
	stock := airdropStock(t, s, c.ID)
	require.EqualValues(t, 36, *stock.Remaining)
	require.EqualValues(t, 7, stock.Searches)
}

func TestRepeatWinDecaySerializesConcurrentSearches(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	c, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {
		c.DrawMode, c.MaxWinsPerUser = "probability", 20
		rate := 100.0
		c.Prizes[0].RepeatWinDecayPercent = &rate
		c.Prizes[0].Probability, c.Prizes[0].Stock = 1000000, 20
	})
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, fmt.Sprint(i))
			require.NoError(t, err)
		}(i)
	}
	wg.Wait()
	stock := airdropStock(t, s, c.ID)
	require.EqualValues(t, 1, stock.Awarded)
	require.EqualValues(t, 10, stock.Searches)
}

func TestRepeatWinDecayIndividualRatesAndReorderedLiveEdits(t *testing.T) {
	s := storetest.Open(t)
	ctx := context.Background()
	secondItem, err := s.UpsertItem("decay-independent", "Second", "", "grant_points", `{"points":1}`)
	require.NoError(t, err)
	zero, full := 0.0, 100.0
	c, run := weightedAirdrop(t, s, func(c *lottery.AirdropConfig) {
		c.DrawMode, c.MaxWinsPerUser, c.RepeatWinDecayPercent = "probability", 20, 100
		c.Prizes[0].Probability, c.Prizes[0].Stock = 1000000, 20
		c.Prizes[0].RepeatWinDecayPercent = &full
		c.Prizes = append(c.Prizes, lottery.AirdropPrize{ItemID: secondItem, Name: "Second", PrizeType: lottery.PrizeItem, Value: 1, Stock: 20, RepeatWinDecayPercent: &zero})
	})
	claim := func(key string, won bool, itemID int64) {
		t.Helper()
		result, err := s.ClaimAirdropAttempt(ctx, 2, run, nil, nil, key)
		require.NoError(t, err)
		require.Equal(t, won, result.Won)
		if won {
			require.Equal(t, itemID, result.ItemID)
		}
	}
	firstItem := c.Prizes[0].ItemID
	claim("first", true, firstItem)
	claim("first-repeat", false, 0)
	c.Prizes[0].Probability, c.Prizes[1].Probability = 0, 1000000
	c.Prizes[0], c.Prizes[1] = c.Prizes[1], c.Prizes[0]
	c.Prizes[0].Stock = 100
	_, err = s.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	claim("second", true, secondItem)
	claim("second-repeat", true, secondItem)
	c.Prizes[0].RepeatWinDecayPercent = &full
	_, err = s.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	claim("second-disabled", false, 0)
	c.Prizes[0].Probability, c.Prizes[1].Probability = 0, 1000000
	c.Prizes[1].RepeatWinDecayPercent = &zero
	_, err = s.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	claim("first-enabled", true, firstItem)
	c.Prizes[1].RepeatWinDecayPercent = &full
	_, err = s.SaveAirdrop(ctx, c)
	require.NoError(t, err)
	claim("first-disabled", false, 0)
	stock := airdropStock(t, s, c.ID)
	require.EqualValues(t, 40, *stock.Total)
	require.EqualValues(t, 36, *stock.Remaining)
	require.EqualValues(t, 7, stock.Searches)
}
