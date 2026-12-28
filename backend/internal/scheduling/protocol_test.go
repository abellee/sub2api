package scheduling

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestQualityMonitorMetricWeights(t *testing.T) {
	require.Equal(t, 70., Evidence{}.Baseline())
	e := Evidence{Outputs: 100, Followups: 80, Cache: 1, First: 100, MedianMS: 5000}
	require.Equal(t, 89.5, e.Baseline())
	weak := e
	weak.Cache = .6
	require.Equal(t, 40., e.Baseline()-weak.Baseline())
	weak = e
	weak.Outputs, weak.Failed = 90, 10
	require.Equal(t, 30., e.Baseline()-weak.Baseline())
	weak = e
	weak.Slow = 50
	weak.MedianMS = 15000
	require.Less(t, weak.Baseline(), e.Baseline())
	weak = e
	weak.Followups = 1
	weak.Cache = 0
	require.Greater(t, weak.Baseline(), 70.)
}
