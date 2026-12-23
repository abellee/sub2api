package qualityd

import (
	"context"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMeasurements(t *testing.T) {
	s, err := Open(context.Background(), ":memory:", "test", "")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	p := Point{2, 2, "m", "responses"}
	const end int64 = 1800000000
	traffic := []Live{
		{Point: p, Bucket: end - 1800, N: 1, First: 100, Tail: 200, Input: 50, Read: 0, SpeedN: 1, Speed: 20},
		{Point: p, Bucket: end - 30, N: 3, First: 300, Tail: 500, Duration: 450, DurationN: 3, Failures: 1},
		{Point: p, Bucket: end - 3600, N: 2}, {Point: p, Bucket: end - 86400, N: 7},
		{Point: p, Bucket: end, N: 10}, {Point: p, Bucket: end - 86430, N: 20},
		{Point: Point{2, 20, "m", "responses"}, Bucket: end - 60, N: 60},
		{Point: Point{2, 2, "m/2/other", "responses"}, Bucket: end - 90, N: 70},
	}
	for _, v := range traffic {
		require.NoError(t, put(s.db, "live", fmt.Sprintf("%s/%d", v.IDKey(), v.Bucket), v.Bucket, v))
	}
	for i, v := range []Result{
		{Target: Target{Point: p}, At: end - 1800, Data: map[string]float64{"cache": 0}},
		{Target: Target{Point: p}, At: end - 45, Data: map[string]float64{"duration": 300, "cache": 0, "reuse": 80}},
		{Target: Target{Point: Point{2, 2, "m", "chat"}}, At: end - 30, Data: map[string]float64{"first": 200}},
		{Target: Target{Point: Point{3, 2, "m", "responses"}}, At: end - 30, Data: map[string]float64{"first": 200}},
		{Target: Target{Point: p}, At: end, Data: map[string]float64{"duration": 200}},
	} {
		require.NoError(t, put(s.db, "result", fmt.Sprint(i), v.At, v))
	}
	for minutes, n := range map[int]int{30: 4, 60: 6, 1440: 13} {
		m, err := s.measurements(p, end, minutes)
		require.NoError(t, err)
		require.Equal(t, n, m.Real.N)
		require.Equal(t, end-int64(minutes)*60, m.From)
		require.Equal(t, end, m.Until)
		require.Equal(t, 2, m.ActiveSamples)
		require.Equal(t, map[string]float64{"duration": 300, "reuse": 40, "cache": 0}, m.ActiveMetrics)
		require.NotNil(t, m.Last)
		require.Equal(t, end-45, m.Last.At)
		if minutes == 30 {
			require.Equal(t, map[string]float64{"first": 250, "tail": 425, "duration": 450, "speed": 20, "cache": 0, "success": 80}, m.Metrics)
		}
	}
	empty, err := s.measurements(Point{2, 2, "missing", "responses"}, end, 30)
	require.NoError(t, err)
	require.Empty(t, empty.Metrics)
	require.Nil(t, empty.Last)
	require.Empty(t, empty.ActiveMetrics)
	for _, minutes := range []int{0, 30, 60, 90, 1440} {
		req := httptest.NewRequest("GET", fmt.Sprintf("%smeasurements?group=2&account=2&protocol=responses&model=m&minutes=%d", Prefix, minutes), nil)
		_, err = s.dispatch(req)
		if minutes == 0 || minutes == 90 {
			require.Error(t, err)
		} else {
			require.NoError(t, err)
		}
	}
}
