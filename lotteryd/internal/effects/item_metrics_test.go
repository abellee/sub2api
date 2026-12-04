package effects

import (
	"github.com/stretchr/testify/require"
	"math"
	"testing"
)

func TestItemMetricsStrictBoundariesAndMissingFacts(t *testing.T) {
	rate, first := 50.0, int64(1000)
	scope := ItemUsageScope{CacheRateBelow: &rate, FirstTokenAboveMS: &first}
	require.NoError(t, scope.Validate())
	data := map[string]string{"input_tokens": "60", "cache_creation_tokens": "20", "cache_read_tokens": "20", "first_token_ms": "1001"}
	require.True(t, scope.Matches(data))
	data["first_token_ms"] = "1000"
	require.False(t, scope.Matches(data))
	data["first_token_ms"] = "1001"
	data["cache_read_tokens"] = "80"
	require.False(t, scope.Matches(data))
	data["cache_read_tokens"] = "20"
	for _, key := range []string{"input_tokens", "cache_creation_tokens", "cache_read_tokens", "first_token_ms"} {
		old := data[key]
		for _, bad := range []string{"", "-1", "NaN", "1.5", "9223372036854775808"} {
			data[key] = bad
			require.False(t, scope.Matches(data), key+bad)
		}
		delete(data, key)
		require.False(t, scope.Matches(data))
		data[key] = old
	}
	for _, key := range []string{"input_tokens", "cache_creation_tokens", "cache_read_tokens"} {
		data[key] = "0"
	}
	require.True(t, scope.Matches(data))
	rate = 0
	require.False(t, scope.Matches(data))
	rate = 100
	data["input_tokens"] = "9223372036854775807"
	data["cache_read_tokens"] = "9223372036854775807"
	require.True(t, scope.Matches(data)) // Token sums must not overflow int64.
	for _, bad := range []float64{-1, 101, math.NaN(), math.Inf(1)} {
		rate = bad
		require.Error(t, scope.Validate())
	}
	rate = 50
	for _, bad := range []int64{-1, math.MaxInt32 + 1} {
		first = bad
		require.Error(t, scope.Validate())
	}
	require.True(t, (ItemUsageScope{}).Matches(nil))
}
