package lottery

import (
	"math"
	"math/rand"
	"testing"

	"github.com/stretchr/testify/require"
)

// Reproducible, local-only example; it calls the same picker as real searches.
func TestAirdropOverlappingSimulation50(t *testing.T) {
	half := 50.0
	c := AirdropConfig{MaxWinsPerUser: 50, Prizes: []AirdropPrize{
		{ItemID: 1, Name: "A", Probability: 200000, Stock: 100, RepeatWinDecayPercent: &half},
		{ItemID: 2, Name: "B", Probability: 500000, Stock: 100, RepeatWinDecayPercent: &half},
		{ItemID: 3, Name: "C", Probability: 900000, Stock: 100, RepeatWinDecayPercent: &half},
	}}
	remaining := []int64{100, 100, 100}
	wins := map[int64]int{}
	// Display the configured 50% decay; selection still uses the production picker.
	thresholds := func() [3]int {
		var values [3]int
		for i, p := range c.Prizes {
			values[i] = int(float64(p.Probability) * math.Pow(0.5, float64(wins[p.ItemID])))
		}
		return values
	}
	rng := rand.New(rand.NewSource(20261208))
	totalWins, empty := 0, 0
	t.Log("SIM_CONFIG: single user; seed=20261208; max wins=50; A=20%, B=50%, C=90%; each stock=100, decay=50%")
	for i := 1; i <= 50; i++ {
		roll := rng.Intn(1000000)
		before := thresholds()
		index := c.ProbabilityPrizeIndex(roll, wins, remaining)
		result := "empty: no threshold matched"
		if totalWins >= c.WinLimit() {
			index = -1
			result = "empty: win limit"
		} else if remaining[0]+remaining[1]+remaining[2] == 0 {
			result = "empty: sold out"
		}
		if index >= 0 {
			require.Positive(t, remaining[index])
			prize := c.Prizes[index]
			remaining[index]--
			wins[prize.ItemID]++
			totalWins++
			result = prize.Name
		} else {
			empty++
		}
		after := thresholds()
		for j := range c.Prizes {
			if j == index {
				require.Equal(t, before[j]/2, after[j])
			} else {
				require.Equal(t, before[j], after[j])
			}
		}
		t.Logf("SIM_ROW: %02d | %.4f%% | %.4f%%, %.4f%%, %.4f%% | %s | %.4f%%, %.4f%%, %.4f%% | %d", i, float64(roll)/10000,
			float64(before[0])/10000, float64(before[1])/10000, float64(before[2])/10000, result,
			float64(after[0])/10000, float64(after[1])/10000, float64(after[2])/10000, totalWins)
	}
	require.Equal(t, 50, totalWins+empty)
	require.LessOrEqual(t, totalWins, c.WinLimit())
	for i, p := range c.Prizes {
		require.Positive(t, wins[p.ItemID])
		require.EqualValues(t, p.Stock, remaining[i]+int64(wins[p.ItemID]))
	}
	t.Logf("SIM_TOTAL: wins=%d empty=%d A=%d B=%d C=%d stock=%d,%d,%d", totalWins, empty, wins[1], wins[2], wins[3], remaining[0], remaining[1], remaining[2])
}
