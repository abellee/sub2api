package qualityd

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func testRoutingPolicy() *RoutingPolicy {
	return &RoutingPolicy{Enabled: true, Minutes: 5, Passes: 3, Failures: 2, Rules: []RoutingRule{
		{"cache", new(70.)}, {"first", new(5.)},
	}}
}

func TestRoutingRulePriorityAndWindow(t *testing.T) {
	const end = 1800000000
	p := testRoutingPolicy()
	values := map[int64]map[string]float64{
		end:       {"cache": 0},
		end - 60:  {"cache": 70, "first": 8},
		end - 120: {"cache": 90, "first": 9},
		end - 180: {"cache": 80, "first": 10},
		end - 240: {"cache": 0},
		end - 300: {"cache": 0},
		end - 360: {"cache": 0},
	}
	window := p.Count(end, values)
	require.Equal(t, 3, window.Counts[0].Passes)
	require.Equal(t, 2, window.Counts[0].Failures)
	require.Equal(t, 3, window.Counts[1].Failures)
	require.Equal(t, 70., *window.Counts[0].Last)
	d := p.decide(window, RoutingDecision{}, end)
	require.False(t, d.Intervene)
	require.Equal(t, 1, d.Priority)
	require.Equal(t, "pass", d.Reason)
	p.Rules[0], p.Rules[1] = p.Rules[1], p.Rules[0]
	d = p.decide(p.Count(end, values), d, end)
	require.True(t, d.Intervene)
	require.Equal(t, 1, d.Priority)
	delete(values[end-60], "first")
	delete(values[end-120], "first")
	d = p.decide(p.Count(end, values), d, end)
	require.False(t, d.Intervene)
	require.Equal(t, 2, d.Priority)
	p.Consecutive = true
	values[end-60]["first"] = 5
	w := p.Count(end, values)
	require.Equal(t, 1, w.Counts[0].Passes)
	require.Zero(t, w.Counts[0].Failures)
	require.Equal(t, 3, w.Counts[1].Passes)
	delete(values[end-120], "cache")
	require.Equal(t, 1, p.Count(end, values).Counts[1].Passes)
	p.Fixed = true
	// Only the new interval's first minute counts, even though older data exists.
	require.Equal(t, int64(end), p.Count(end+60, values).Start)
	require.Equal(t, 1, p.Count(end+60, values).Counts[1].Failures)
	require.Equal(t, int64(end-300), p.Count(end, values).Start)
}

func TestRoutingValidation(t *testing.T) {
	for _, change := range []func(*RoutingPolicy){
		func(p *RoutingPolicy) { p.Minutes = 0 },
		func(p *RoutingPolicy) { p.Minutes = 1441 },
		func(p *RoutingPolicy) { p.Passes = 6 },
		func(p *RoutingPolicy) { p.Failures = 0 },
		func(p *RoutingPolicy) { p.Rules = nil },
		func(p *RoutingPolicy) { p.Rules[1].Metric = "cache" },
		func(p *RoutingPolicy) { p.Rules[1].Metric = "unknown" },
		func(p *RoutingPolicy) { p.Rules[0].Threshold = new(101.) },
		func(p *RoutingPolicy) { p.Rules[1].Threshold = nil },
		func(p *RoutingPolicy) { p.Rules[1].Threshold = new(-1.) },
	} {
		plan := DefaultPlan()
		plan.Model = "m"
		plan.PassiveOnly = true
		plan.Routing = testRoutingPolicy()
		require.NoError(t, plan.Validate())
		change(plan.Routing)
		require.Error(t, plan.Validate())
	}
}

func TestRoutingNoReadingAndPending(t *testing.T) {
	const end = 1800000000
	p := testRoutingPolicy()
	previous := RoutingDecision{Intervene: true, RoutingWindow: RoutingWindow{End: end - 60}}
	w := p.Count(end, map[int64]map[string]float64{end - 60: {"cache": 0}})
	d := p.decide(w, previous, end)
	require.True(t, d.Intervene)
	require.Equal(t, "pending", d.Reason)
	require.False(t, p.decide(w, RoutingDecision{}, end).Intervene)
	require.Equal(t, d, p.decide(w, d, end+30))
	require.True(t, p.decide(w, d, end+300).Intervene)
	require.False(t, p.decide(w, d, end+ChannelMaxLag+1).Intervene)
	require.False(t, p.decide(RoutingWindow{}, d, end).Intervene)
	require.False(t, p.decide(p.Count(end, nil), d, end).Intervene)
	p.Consecutive = true
	gap := p.Count(end, map[int64]map[string]float64{end - 120: {"cache": 80}})
	require.Zero(t, gap.Counts[0].Passes)
	require.Equal(t, 80., *gap.Counts[0].Last)
	require.True(t, p.decide(gap, d, end).Intervene)
}

func TestRoutingGatesOnlyPublishedRanks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "routing.db")
	s, err := Open(context.Background(), path, "test", "")
	require.NoError(t, err)
	c := Defaults()
	p := DefaultPlan()
	p.Enabled, p.Route, p.PassiveOnly, p.Group, p.Model, p.Min = true, true, true, 2, "m", 10
	p.Routing = testRoutingPolicy()
	c.Plans = []Plan{p}
	c.Schemes[0].Weights = map[string]float64{"success": 100}
	require.NoError(t, s.save(c))
	point := Point{2, 10, "m", "responses"}
	start := time.Now().Unix()/60*60 - 600
	b := Batch{Targets: []Target{{point, "unit"}}, Collected: start, Revision: s.cfg.Revision}
	run := func() Update { u, e := s.syncBatch(b); require.NoError(t, e); return u }
	require.Empty(t, run().Ranks)
	b.Live = []Live{{Point: point, Bucket: start, N: 20}}
	b.Collected += 300
	series := map[int64]map[string]float64{
		b.Collected - 60: {"cache": 60}, b.Collected - 120: {"cache": 65},
	}
	route := func() { b.Routing = map[string]RoutingWindow{p.Key(): p.Routing.Count(b.Collected, series)} }
	route()
	require.Len(t, run().Ranks, 1)
	require.Len(t, run().Ranks, 1)
	get := func() Row { var row Row; require.NoError(t, fetch(s.db, "row", point.IDKey(), &row)); return row }
	row := get()
	require.True(t, row.Routed)
	require.Equal(t, 100., row.Reference.Score)
	// The state survives a restart while the score is between observation windows.
	require.NoError(t, s.Close())
	s, err = Open(context.Background(), path, "test", "")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	delete(series, b.Collected-120)
	route()
	require.Len(t, run().Ranks, 1)
	require.Equal(t, "pending", s.routing[p.Key()].Reason)
	for i := int64(1); i <= 3; i++ {
		series[b.Collected-i*60] = map[string]float64{"cache": 75}
	}
	route()
	require.Empty(t, run().Ranks)
	require.False(t, get().Routed)
	require.Equal(t, row.Reference, get().Reference)
	require.False(t, get().Inactive)
	state, err := s.dispatch(httptest.NewRequest("GET", Prefix+"state", nil))
	require.NoError(t, err)
	require.Equal(t, "pass", state.(map[string]any)["Routing"].(RoutingDecisions)[p.Key()].Reason)
	cfg := s.cfg
	cfg.Plans = []Plan{p}
	cfg.Plans[0].Routing = testRoutingPolicy()
	cfg.Plans[0].Routing.Passes = 4
	require.True(t, sameEvaluation(p, cfg.Plans[0]))
	require.NoError(t, s.save(cfg))
	require.Empty(t, s.routing)
	require.Equal(t, row.Reference, get().Reference)
	b.Revision = s.cfg.Revision
	b.Routing = nil
	require.Empty(t, run().Ranks)
	cfg = s.cfg
	cfg.Plans = []Plan{p}
	cfg.Plans[0].Routing = nil
	require.NoError(t, s.save(cfg))
	b.Revision = s.cfg.Revision
	require.Len(t, run().Ranks, 1)
	cfg = s.cfg
	cfg.PauseRouting = true
	require.NoError(t, s.save(cfg))
	b.Revision = s.cfg.Revision
	require.Empty(t, run().Ranks)
}
