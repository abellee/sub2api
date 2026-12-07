package lottery

import (
	"github.com/stretchr/testify/require"
	"math"
	"testing"
)

func TestAirdropDirectProbabilityBoundaries(t *testing.T) {
	c := AirdropConfig{Prizes: []AirdropPrize{{Probability: 100000}, {Probability: 1}}}
	for _, tc := range []struct{ roll, index int }{{-1, -1}, {0, 0}, {99999, 0}, {100000, 1}, {100001, -1}, {999999, -1}, {1000000, -1}} {
		require.Equal(t, tc.index, c.ProbabilityPrizeIndex(tc.roll, nil))
	}
	base := AirdropConfig{Name: "Probability", Mode: "daily", StartTime: "09:00", EndTime: "18:00", StaySeconds: 60, DrawMode: "probability", Prizes: []AirdropPrize{{Name: "A", ItemID: 1, PrizeType: PrizeItem, Value: 1, Stock: 10, Probability: 1000000}}}
	require.NoError(t, base.Validate())
	base.Prizes = append(base.Prizes, AirdropPrize{Name: "B", ItemID: 2, PrizeType: PrizeItem, Value: 1, Stock: 1, Probability: 1})
	require.Error(t, base.Validate())
	base.Prizes[0].Probability = -1
	require.Error(t, base.Validate())
	base.Prizes[0].Probability = 1
	base.Prizes[1].ItemID = 1
	require.Error(t, base.Validate())
}

func TestAirdropRepeatWinDecay(t *testing.T) {
	c := AirdropConfig{RepeatWinDecayPercent: 50, Prizes: []AirdropPrize{{ItemID: 1, Probability: 500000}, {ItemID: 2, Probability: 100000}}}
	for _, tc := range []struct{ wins, probability int }{{0, 500000}, {1, 250000}, {2, 125000}, {3, 62500}, {1000000, 0}} {
		wins := map[int64]int{1: tc.wins}
		if tc.probability > 0 {
			require.Equal(t, 0, c.ProbabilityPrizeIndex(tc.probability-1, wins))
		}
		require.Equal(t, 1, c.ProbabilityPrizeIndex(tc.probability, wins))
		require.Equal(t, 1, c.ProbabilityPrizeIndex(tc.probability+99999, wins))
		require.Equal(t, -1, c.ProbabilityPrizeIndex(tc.probability+100000, wins))
	}
	c.RepeatWinDecayPercent = 100
	require.Equal(t, 1, c.ProbabilityPrizeIndex(0, map[int64]int{1: 1}))
	require.Equal(t, -1, c.ProbabilityPrizeIndex(0, map[int64]int{1: 1, 2: 1}))
	c.RepeatWinDecayPercent = 0
	require.Equal(t, 0, c.ProbabilityPrizeIndex(499999, map[int64]int{1: 20}))
	base := AirdropConfig{Name: "Decay", Mode: "daily", StartTime: "09:00", EndTime: "18:00", StaySeconds: 60, DrawMode: "probability", Prizes: []AirdropPrize{{Name: "A", ItemID: 1, PrizeType: PrizeItem, Value: 1, Stock: 10, Probability: 1000000}}}
	for _, rate := range []float64{0, 0.01, 50, 100} {
		base.RepeatWinDecayPercent = rate
		require.NoError(t, base.Validate())
	}
	for _, rate := range []float64{-1, 100.01, math.NaN(), math.Inf(1)} {
		base.RepeatWinDecayPercent = rate
		require.Error(t, base.Validate())
	}
	base.RepeatWinDecayPercent = 50
	base.DrawMode = ""
	require.Error(t, base.Validate())
}
