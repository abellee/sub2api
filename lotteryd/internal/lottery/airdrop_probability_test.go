package lottery

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestAirdropDirectProbabilityBoundaries(t *testing.T) {
	c := AirdropConfig{Prizes: []AirdropPrize{{Probability: 100000}, {Probability: 1}}}
	for _, tc := range []struct{ roll, index int }{{-1, -1}, {0, 0}, {99999, 0}, {100000, 1}, {100001, -1}, {999999, -1}, {1000000, -1}} {
		require.Equal(t, tc.index, c.ProbabilityPrizeIndex(tc.roll))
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
