package qualityd

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGroupImpactThresholds(t *testing.T) {
	p := monitorTestPlan()
	for _, change := range []func(*MonitorPlan){
		func(v *MonitorPlan) { v.GroupCacheMin = 101 },
		func(v *MonitorPlan) { v.GroupFirstMaxSeconds = -1 },
		func(v *MonitorPlan) { v.Errors.GroupMaxPercent = -0.1 },
	} {
		v := p
		change(&v)
		require.Error(t, validateMonitors([]MonitorPlan{v}))
	}
	p.GroupCacheMin, p.GroupFirstMaxSeconds, p.Errors.GroupMaxPercent = 80, 2, 2.5
	require.NoError(t, validateMonitors([]MonitorPlan{p}))
	p.FirstMaxSeconds, p.CacheStop = 3, 40
	g := &GroupTraffic{Samples: 100, Rate: 80, SourceSamples: 20, SourceRate: 30, FirstSamples: 100, FirstMS: 2000, SourceFirstMS: 6000}
	m := MonitorRow{MonitorTarget: MonitorTarget{Plan: p}, GroupTraffic: g, Cache: &MonitorCache{Samples: 20, Rate: 30, FirstMS: 6000}}
	for range monitorRounds {
		m.evaluateTraffic(600, true)
	}
	require.False(t, m.Demoted || m.Paused || m.VerifyFirst, "equality is acceptable")
	g.Rate, g.SourceRate = 50, 60
	m.evaluateTraffic(660, false)
	require.False(t, m.Paused, "a better source is helping the group")
	g.FirstMS = 2100
	m.evaluateTraffic(720, false)
	require.True(t, m.Demoted && m.VerifyFirst)
	require.NotContains(t, m.Reason, "缓存率")
	g.SourceRate = 30
	m.evaluateTraffic(780, false)
	require.True(t, m.Paused)
	g.Rate, g.FirstMS = 98, 1000
	m.evaluateTraffic(840, false)
	require.True(t, m.Paused, "a stop still requires a passing probe")
	m = MonitorRow{MonitorTarget: MonitorTarget{Plan: p}, GroupTraffic: g}
	m.finish(MonitorResult{Result: Result{Candy: "wrong"}}, 900)
	require.True(t, m.Paused)
}

func TestGroupImpactTimedCacheAndFastRecovery(t *testing.T) {
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "impact.db"), "", "")
	require.NoError(t, err)
	defer s.Close()
	p := monitorTestPlan()
	p.GroupCacheMin = 80
	p.TimedCache.Low, p.TimedCache.Stop = 75, 40
	cfg, err := s.saveMonitor(MonitorEdit{Group: p.Group, Plan: &p})
	require.NoError(t, err)
	b := MonitorBatch{Revision: cfg.Revision, IndependentTraffic: true, SameSource: true, Targets: map[string]MonitorTarget{}}
	for i, name := range []string{"a", "b"} {
		id := int64(i + 1)
		b.Targets[name] = MonitorTarget{Target: Target{Point: Point{Group: p.Group, Account: id, Model: p.Model, Protocol: p.Protocol}}, Members: []MonitorMember{{ID: id, Available: true}}, Plan: p, Available: true}
	}
	tick := func(now int64, rate float64, n int, hit int64) MonitorUpdate {
		u, e := s.syncMonitors(b, now)
		require.NoError(t, e)
		require.Len(t, u.Traffic, 2)
		batch := TrafficBatch{Revision: b.Revision, SameSource: true}
		for _, req := range u.Traffic {
			require.Equal(t, now, req.GroupThrough)
			require.Equal(t, now-600, req.GroupFrom)
			count, hits := n, hit
			if req.Source == "b" {
				count, hits = 80, 98
			}
			reading := TrafficReading{TrafficRequest: req, Window: &MonitorCache{Samples: count, Rate: float64(hits)}, WindowTokens: int64(count) * 100, WindowHits: int64(count) * hits,
				GroupTraffic: &GroupTraffic{Through: now, Samples: count + 80, Rate: rate, SourceRate: float64(hits), SourceSamples: count}}
			batch.Readings = append(batch.Readings, reading)
		}
		u, e = s.recordTraffic(batch, now+1)
		require.NoError(t, e)
		duplicate, e := s.recordTraffic(batch, now+2)
		require.NoError(t, e)
		require.Equal(t, u.Actions, duplicate.Actions)
		return u
	}
	require.Empty(t, tick(1200, 82, 20, 20).Actions)
	require.Equal(t, MonitorLow, tick(1260, 70, 20, 20).Actions[p.Group][1], "healthy minute does not count toward stop")
	u := tick(1320, 84, 20, 20)
	require.Equal(t, MonitorTrial, u.Actions[p.Group][1])
	require.True(t, u.Trials[p.Group][0].Fast)
	require.Equal(t, MonitorTrial, tick(1380, 85, 4, 90).Actions[p.Group][1])
	require.Empty(t, tick(1440, 85, 1, 90).Actions)
	rows, e := s.monitorView()
	require.NoError(t, e)
	require.Nil(t, rows[0].Trial)
	require.Contains(t, rows[0].Note, "5 次")
}

func TestGroupImpactIndividualFirst(t *testing.T) {
	p := monitorTestPlan()
	p.FirstMaxSeconds, p.GroupFirstMaxSeconds = 3, 2
	g := &GroupTraffic{FirstSamples: 80, FirstMS: 1900, AccountFirstMS: map[int64]float64{1: 5000, 2: 3500}}
	m := MonitorRow{MonitorTarget: MonitorTarget{Plan: p, Members: []MonitorMember{{ID: 1}, {ID: 2}}}, GroupTraffic: g}
	m.syncAccountFirst(600)
	record := func(end int64, n int, ms int64) {
		r := TrafficReading{TrafficRequest: TrafficRequest{AccountFrom: m.AccountThrough, AccountThrough: end}, AccountMS: map[int64][]int64{1: slices.Repeat([]int64{ms}, n), 2: slices.Repeat([]int64{3500}, n)}}
		m.recordAccountFirst(r, end)
	}
	record(660, 20, 5000)
	require.Empty(t, m.accountAction(1))
	g.FirstMS = 4000
	record(720, 1, 5000)
	require.Equal(t, MonitorLow, m.accountAction(1))
	require.Empty(t, m.accountAction(2))
	g.FirstMS = 1900
	m.syncAccountFirst(720)
	require.Equal(t, MonitorTrial, m.accountAction(1))
	record(780, 4, 1000)
	require.Equal(t, MonitorTrial, m.accountAction(1))
	record(840, 1, 1000)
	require.Empty(t, m.accountAction(1))
}

func TestGroupImpactMixedTrial(t *testing.T) {
	p := monitorTestPlan()
	p.FirstMaxSeconds, p.GroupFirstMaxSeconds, p.GroupCacheMin = 3, 2, 85
	m := MonitorRow{MonitorTarget: MonitorTarget{Plan: p}, GroupTraffic: &GroupTraffic{FirstSamples: 60, FirstMS: 1500, Samples: 70, Rate: 90, SourceSamples: 20, SourceRate: 10, SourceFirstMS: 5000}, VerifyFirst: true, Trial: &CacheTrial{}}
	m.recordTrial(TrafficReading{Window: &MonitorCache{Samples: 5, FirstSamples: 4, FirstMS: 1000}, WindowTokens: 500, WindowHits: 450}, 600)
	require.NotNil(t, m.Trial)
	m.recordTrial(TrafficReading{Window: &MonitorCache{FirstSamples: 1, FirstMS: 1000}}, 660)
	require.Nil(t, m.Trial)
	require.False(t, m.Demoted || m.VerifyFirst)
	m.Trial, m.VerifyFirst = &CacheTrial{}, true
	m.recordTrial(TrafficReading{Window: &MonitorCache{Samples: 20, FirstSamples: 20, FirstMS: 5000}, WindowTokens: 2000, WindowHits: 200}, 720)
	require.Nil(t, m.Trial)
	require.False(t, m.Paused || m.Demoted, "group within limits after a full trial")
}
