package qualityd

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAccountFirstSeparateFromSourceAndTrial(t *testing.T) {
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "first.db"), "", "")
	require.NoError(t, err)
	defer s.Close()
	p := monitorTestPlan()
	p.FirstMaxSeconds, p.FirstLowPercent, p.RestoreMinutes = 15, 50, 5
	cfg, err := s.saveMonitor(MonitorEdit{Group: p.Group, Plan: &p})
	require.NoError(t, err)
	target := MonitorTarget{Target: Target{Point: Point{Group: p.Group, Account: 1, Model: p.Model, Protocol: p.Protocol}}, Plan: p, Available: true, Members: []MonitorMember{{ID: 1, Available: true}, {ID: 2, Available: true}}}
	b := MonitorBatch{SameSource: true, IndependentTraffic: true, Revision: cfg.Revision, Targets: map[string]MonitorTarget{"shared": target}}
	syncAt := func(now int64) MonitorUpdate {
		u, e := s.syncMonitors(b, now)
		require.NoError(t, e)
		return u
	}
	record := func(req TrafficRequest, now int64, samples []int64) MonitorUpdate {
		r := TrafficReading{TrafficRequest: req, AccountMS: map[int64][]int64{1: samples, 2: slices.Repeat([]int64{1000}, 20)}, Rounds: make([]MonitorCache, (req.Through-req.From)/req.Step)}
		u, e := s.recordTraffic(TrafficBatch{SameSource: true, Revision: cfg.Revision, Readings: []TrafficReading{r}}, now)
		require.NoError(t, e)
		return u
	}
	row := func() MonitorRow { rows, e := s.monitorView(); require.NoError(t, e); return rows[0] }
	require.Empty(t, syncAt(600).Traffic)
	req := syncAt(660).Traffic[0]
	require.Equal(t, int64(600), req.AccountFrom)
	require.Equal(t, req.From, req.Through, "no source round due")
	// Averages above 15 seconds with 9/20 slow requests do not qualify.
	almost := append(slices.Repeat([]int64{10000}, 11), slices.Repeat([]int64{30000}, 9)...)
	require.Empty(t, record(req, 661, almost).Actions)
	require.Empty(t, record(req, 662, []int64{30000}).Actions, "duplicate")
	require.Equal(t, 45, row().AccountFirst[1].Window.Low)
	u := record(syncAt(720).Traffic[0], 721, []int64{30000})
	require.Equal(t, map[int64]string{1: MonitorLow}, u.Actions[p.Group])
	require.False(t, row().Demoted)
	require.Equal(t, 20., row().AccountFirst[1].Average)
	require.Contains(t, row().AccountFirst[1].Reason, "50%")
	require.Equal(t, MonitorLow, syncAt(1020).Actions[p.Group][1])
	u = syncAt(1021)
	require.Equal(t, map[int64]string{1: MonitorTrial}, u.Actions[p.Group])
	require.Equal(t, []int64{1}, u.Trials[p.Group][0].Accounts)
	req = syncAt(1080).Traffic[0]
	require.Equal(t, int64(1021), req.TrialSince[1])
	require.Equal(t, MonitorTrial, record(req, 1081, slices.Repeat([]int64{28000}, 19)).Actions[p.Group][1])
	require.Equal(t, MonitorLow, record(syncAt(1140).Traffic[0], 1141, []int64{28000}).Actions[p.Group][1])
	require.Equal(t, MonitorTrial, syncAt(1441).Actions[p.Group][1])
	require.Empty(t, record(syncAt(1500).Traffic[0], 1501, slices.Repeat([]int64{15000}, 20)).Actions)
	require.Empty(t, row().AccountFirst[1].Reason)
	target.Members = target.Members[1:]
	b.Targets["shared"] = target
	syncAt(1510)
	require.NotContains(t, row().AccountFirst, int64(1))
}

func TestAccountFirstThresholdAndLastAccount(t *testing.T) {
	p := monitorTestPlan()
	p.FirstMaxSeconds, p.FirstLowPercent = 15, 50
	m := MonitorRow{MonitorTarget: MonitorTarget{Plan: p, Target: Target{Point: Point{Group: 8}}, Available: true, Members: []MonitorMember{{ID: 1, Available: true}}}}
	m.syncAccountFirst(600)
	req := TrafficReading{TrafficRequest: TrafficRequest{AccountFrom: 600, AccountThrough: 660}, AccountMS: map[int64][]int64{1: append(slices.Repeat([]int64{20000}, 10), slices.Repeat([]int64{10000}, 10)...)}}
	m.recordAccountFirst(req, 660)
	require.Zero(t, m.AccountFirst[1].RestoreAt, "mean equals threshold")
	m.AccountFirst[1].TrialSince = 670
	states := monitorStore{"one": {Row: m}}
	require.Equal(t, MonitorLow, states.update().Actions[8][1], "last account must still serve requests")
	require.Empty(t, states.update().Trials[8])
	m.Paused = true
	require.Equal(t, MonitorStop, m.accountAction(1))
	m.Plan.FirstMaxSeconds = 0
	m.syncAccountFirst(720)
	require.Nil(t, m.AccountFirst)
	require.Zero(t, m.AccountThrough)
}

func TestFirstDemotionRequiresFreshTraffic(t *testing.T) {
	for _, withCache := range []bool{true, false} {
		p := monitorTestPlan()
		if !withCache {
			p.CacheMin = 0
		}
		p.FirstMaxSeconds, p.FirstLowPercent = 15, 50
		m := MonitorRow{MonitorTarget: MonitorTarget{Plan: p}, Cache: &MonitorCache{FirstMS: 30000, Samples: 1, Rate: 95}}
		for range 10 {
			m.evaluateTraffic(600, true)
		}
		m.Cache.FirstMS = 1000
		for range 10 {
			m.evaluateTraffic(600, true)
		}
		require.True(t, m.VerifyFirst)
		m.evaluateTraffic(610, true)
		require.True(t, m.Demoted, "one better round cannot skip the trial")
		m.observe(900, "")
		require.NotNil(t, m.Trial)
		reading := TrafficReading{TrafficRequest: TrafficRequest{WindowThrough: 960}, Window: &MonitorCache{FirstSamples: 19, FirstMS: 20000}}
		if withCache {
			reading.Window.Samples, reading.WindowTokens, reading.WindowHits = 20, 100, 99
		}
		m.recordTrial(reading, 960)
		require.NotNil(t, m.Trial, "healthy cache alone is insufficient")
		reading.Window.FirstSamples, reading.Window.FirstMS = 1, 1000
		reading.WindowThrough = 1020
		m.recordTrial(reading, 1020)
		require.True(t, m.Demoted)
		require.Nil(t, m.Trial)
		require.Contains(t, m.Reason, "19.05 秒")
		m.observe(m.RestoreAt, "")
		reading.Window.FirstSamples, reading.Window.FirstMS = 20, 15000
		reading.WindowThrough = m.ObserveSince + 60
		m.recordTrial(reading, reading.WindowThrough)
		require.False(t, m.VerifyFirst || m.Demoted)
		require.Nil(t, m.Trial)
	}
}
