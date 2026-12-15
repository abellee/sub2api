package lottery

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestEmberRewardBounds(t *testing.T) {
	r := EmberRewards{Budget: 1, Ranges: []EmberRange{{0.1, 0.3, 25}, {0.5, 1, 50}}}
	require.NoError(t, r.Validate())
	for _, c := range [][4]int64{{0, 0, 10, 30}, {249999, 35, 10, 30}, {250000, 35, 50, 65}, {250000, 51, 50, 49}, {499999, 0, 50, 100}, {500000, 0, 0, 0}} {
		lo, hi := r.Pick(c[0], c[1], 1)
		require.Equal(t, c[2], lo)
		require.Equal(t, c[3], hi)
	}
	r.Ranges[1].Probability = 80
	require.NoError(t, r.Validate())
	r.Ranges[1].Probability = 50
	r.Ranges[1].Min = 0.3
	require.Error(t, r.Validate())
	r.Ranges[1].Min = 0.5
	r.Ranges[1].Probability = 75.00001
	require.Error(t, r.Validate())
}
