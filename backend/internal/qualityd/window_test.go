package qualityd

import (
	"context"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestCompletedWindowControlsFollowingWindow(t *testing.T) {
	s, err := Open(context.Background(), ":memory:", "test", "")
	require.NoError(t, err)
	defer s.Close()
	p := DefaultPlan()
	p.Enabled, p.Route, p.PassiveOnly, p.Group, p.Model, p.Min = true, true, true, 2, "test", 0
	s.cfg.Plans = []Plan{p}
	s.cfg.Schemes[0].Weights = map[string]float64{"success": 100}
	point := Point{2, 10, "test", "responses"}
	start := time.Now().Unix()/30*30 - 600
	b := Batch{Targets: []Target{{point, "unit"}}}
	syncAt := func(offset int64) []Rank {
		b.Collected = start + offset
		u, err := s.syncBatch(b)
		require.NoError(t, err)
		require.Empty(t, u.Jobs)
		return u.Ranks
	}
	require.Empty(t, syncAt(0))
	b.Live = []Live{{Point: point, Bucket: start, N: 20}}
	require.Empty(t, syncAt(30))
	b.Live = append(b.Live, Live{Point: point, Bucket: start + 150, Failures: 5})
	first := syncAt(300)
	require.Len(t, first, 1)
	require.Equal(t, 33.3, first[0].Score)
	b.Live = append(b.Live, Live{Point: point, Bucket: start + 300, N: 20})
	require.Equal(t, first[0].Score, syncAt(330)[0].Score)
	var row Row
	require.NoError(t, fetch(s.db, "row", point.IDKey(), &row))
	require.Equal(t, 100., row.Score)
	require.Equal(t, 100., syncAt(600)[0].Score)
}

func TestSmallSampleVisibleWithoutChangingRouting(t *testing.T) {
	s, err := Open(context.Background(), ":memory:", "test", "")
	require.NoError(t, err)
	defer s.Close()
	p := DefaultPlan()
	p.Enabled, p.Route, p.PassiveOnly, p.Group, p.Model, p.Min = true, true, true, 2, "test", 0
	s.cfg.Plans = []Plan{p}
	s.cfg.Schemes[0].Weights = map[string]float64{"success": 100}
	point := Point{2, 10, "test", "responses"}
	start := time.Now().Unix()/30*30 - 600
	b := Batch{Collected: start, Targets: []Target{{point, "unit"}}}
	_, err = s.syncBatch(b)
	require.NoError(t, err)
	b.Collected += 300
	b.Live = []Live{{Point: point, Bucket: start, Failures: 1}}
	u, err := s.syncBatch(b)
	require.NoError(t, err)
	require.Empty(t, u.Ranks)
	var r Row
	require.NoError(t, fetch(s.db, "row", point.IDKey(), &r))
	require.True(t, r.Known)
	require.True(t, r.Provisional)
	require.Zero(t, r.Score)
	require.False(t, r.Reference.Known)
	samples, err := pointItems[Sample](s.db, "sample", point, start, start+300)
	require.NoError(t, err)
	require.Len(t, samples, 2)
	require.False(t, samples[0].Known)
	require.True(t, samples[1].Known)
	require.Zero(t, samples[1].Score)

	b.Live = []Live{{Point: point, Bucket: b.Collected, N: 5}}
	b.Collected += 300
	u, err = s.syncBatch(b)
	require.NoError(t, err)
	require.Len(t, u.Ranks, 1)
	require.Equal(t, 100., u.Ranks[0].Score)
	require.InDelta(t, p.Boost*0.125, u.Ranks[0].Boost, .00001)
}

func TestRepeatedProbesThenGapWithoutRouting(t *testing.T) {
	s, err := Open(context.Background(), ":memory:", "test", "")
	require.NoError(t, err)
	defer s.Close()
	p := DefaultPlan()
	p.Enabled, p.Group, p.Model, p.Min = true, 2, "test", 2
	s.cfg.Plans = []Plan{p}
	s.cfg.Schemes[0].Weights = map[string]float64{"success": 100}
	point := Point{2, 10, "test", "responses"}
	target := Target{point, "unit"}
	start := time.Now().Unix()/30*30 - 300
	b := Batch{Targets: []Target{target}, Slots: 1}
	for i, value := range []float64{100, 80} {
		b.Collected = start + int64(i*60)
		u, err := s.syncBatch(b)
		require.NoError(t, err)
		require.Empty(t, u.Ranks)
		require.Len(t, u.Jobs, 1)
		_, err = s.finish(Result{Target: target, ID: u.Jobs[0].ID, At: b.Collected + 10, Calls: 1, Data: map[string]float64{"success": value}})
		require.NoError(t, err)
	}
	b.Collected = start + 300
	u, err := s.syncBatch(b)
	require.NoError(t, err)
	require.Empty(t, u.Jobs)
	require.Empty(t, u.Ranks)
	var row Row
	require.NoError(t, fetch(s.db, "row", point.IDKey(), &row))
	require.Equal(t, 2, row.ActiveSamples)
	require.Equal(t, 66.7, row.Reference.Score)
	require.Equal(t, start+420, row.Next)
	samples, err := pointItems[Sample](s.db, "sample", point, start, start+300)
	require.NoError(t, err)
	require.Len(t, samples, 3)
	require.Equal(t, 100., samples[1].Score)
	require.Equal(t, 66.7, samples[2].Score)
}
