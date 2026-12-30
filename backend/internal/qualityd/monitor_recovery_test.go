package qualityd

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCacheWindowOtherSessions(t *testing.T) {
	p := monitorTestPlan()
	p.TimedCache = TimedCachePolicy{Minutes: 5, MinSamples: 20, Low: 85, Stop: 70}
	reading := TrafficReading{TrafficRequest: TrafficRequest{WindowFrom: 300, WindowThrough: 600},
		Window: &MonitorCache{Samples: 24, Rate: 65}, WindowTokens: 1000, WindowHits: 650,
		LargestSamples: 1, LargestTokens: 400, LargestMiss: 320}
	m := MonitorRow{MonitorTarget: MonitorTarget{Plan: p}}
	m.recordNormalTraffic(reading, 601)
	require.Equal(t, &OtherSessions{Samples: 23, Rate: 95}, m.TimedCache.Other)
	require.Equal(t, 65., m.TimedCache.Rate)
	require.False(t, m.Demoted || m.Paused)
	require.Zero(t, m.TimedCache.BelowStopSince)

	reading.WindowThrough += 60
	reading.LargestSamples = 24
	reading.LargestTokens, reading.LargestMiss = 1000, 350
	m.recordNormalTraffic(reading, 661)
	require.Equal(t, &OtherSessions{}, m.TimedCache.Other)
	require.False(t, m.Demoted || m.Paused)

	reading.WindowThrough += 60
	reading.LargestSamples, reading.LargestTokens, reading.LargestMiss = 4, 400, 250
	m.recordNormalTraffic(reading, 721)
	require.True(t, m.Demoted && m.CacheOnly)
	require.False(t, m.Paused)
	require.Equal(t, 20, m.TimedCache.Other.Samples)
	reading.WindowThrough += 60
	reading.LargestSamples = 5
	m.recordNormalTraffic(reading, 781)
	require.True(t, m.Demoted, "19 remaining turns cannot prove recovery")
	reading.WindowThrough += 60
	reading.LargestSamples, reading.LargestMiss = 4, 310
	m.recordNormalTraffic(reading, 841)
	require.False(t, m.Demoted || m.CacheOnly)
	require.Nil(t, m.Trial)

	reading.WindowFrom, reading.WindowThrough = 841, 900
	reading.LargestMiss = 175
	m.recordNormalTraffic(reading, 901)
	require.Nil(t, m.TimedCache.Other)
	require.True(t, m.Demoted, "exactly half is not a majority")
	reading.WindowThrough += 60
	m.recordNormalTraffic(reading, 961)
	require.True(t, m.Paused)
	require.False(t, m.CacheOnly)
}

func TestCacheEarlyPassRequiresFreshEvidence(t *testing.T) {
	p := monitorTestPlan()
	p.CacheMin = 90
	p.TimedCache = TimedCachePolicy{Minutes: 5, MinSamples: 20, Low: 85, Stop: 70}
	normal := MonitorRow{MonitorTarget: MonitorTarget{Plan: p, History: CacheHistory{Through: 590, Samples: 100, Rate: 95}},
		TimedCache: TimedCacheReading{Through: 600, Samples: 24, Rate: 80}}
	normal.evaluateTraffic(601, false)
	require.True(t, normal.Demoted)
	sample := func(n int, rate int64) TrafficReading {
		return TrafficReading{Window: &MonitorCache{Samples: n}, WindowTokens: int64(n) * 100, WindowHits: int64(n) * rate}
	}
	m := normal
	m.observe(900, "")
	m.recordTrial(sample(9, 95), 960)
	require.NotNil(t, m.Trial)
	m.recordTrial(sample(1, 95), 1020)
	require.Nil(t, m.Trial)
	require.False(t, m.CacheOnly || m.Demoted || m.Paused)
	require.Contains(t, m.Note, "10 次真实续轮")

	for name, change := range map[string]func(*MonitorRow){
		"short history":      func(m *MonitorRow) { m.History.Samples = 99 },
		"weak history":       func(m *MonitorRow) { m.History.Rate = 94.99 },
		"expired history":    func(m *MonitorRow) { m.History.Through = 1 },
		"latency":            func(m *MonitorRow) { m.VerifyFirst = true },
		"retest":             func(m *MonitorRow) { m.stop(700, "糖果题答错") },
		"stricter threshold": func(m *MonitorRow) { m.Plan.CacheMin = 98 },
		"odd target":         func(m *MonitorRow) { m.Plan.TimedCache.MinSamples = 21 },
	} {
		t.Run(name, func(t *testing.T) {
			m := normal
			change(&m)
			m.observe(3610, "")
			m.recordTrial(sample(10, 99), 3670)
			require.NotNil(t, m.Trial)
			require.False(t, m.Demoted || m.Paused)
		})
	}
	m = normal
	m.observe(900, "")
	m.recordTrial(sample(10, 90), 960)
	require.NotNil(t, m.Trial)
	m.recordTrial(sample(10, 90), 1020)
	require.Nil(t, m.Trial)
	require.False(t, m.Demoted || m.Paused)
	m = normal
	m.observe(900, "")
	m.recordTrial(sample(10, 10), 960)
	require.NotNil(t, m.Trial)
	m.recordTrial(sample(10, 10), 1020)
	require.True(t, m.Paused)
}

func TestCacheTrialExtraShare(t *testing.T) {
	states := monitorStore{}
	for i, name := range []string{"strong", "retest", "slow"} {
		id := int64(i + 1)
		row := MonitorRow{MonitorTarget: MonitorTarget{Target: Target{Point: Point{Group: 8}}, Members: []MonitorMember{{ID: id, Available: true}}, Available: true, Plan: monitorTestPlan(), History: CacheHistory{Through: 970, Samples: 200, Rate: 96}},
			ObserveSince: 1000, Trial: &CacheTrial{}, CacheOnly: name != "retest", VerifyFirst: name == "slow"}
		states[name] = &monitorState{Row: row}
	}
	share := func(at int64) int {
		states.focusTrials(at)
		total := 0
		for _, trial := range states.update().Trials[8] {
			if trial.ExtraPercent > 0 {
				require.Equal(t, []int64{1}, trial.Accounts)
			}
			total += trial.ExtraPercent
		}
		return total
	}
	require.Equal(t, 5, share(1000))
	delete(states, "slow")
	require.Zero(t, share(1599))
	require.Equal(t, 5, share(1600))
	require.Equal(t, 10, share(2800))
	m := &states["strong"].Row
	m.Trial.Samples, m.Trial.Rate = 5, 60
	require.Zero(t, share(2810))
	m.Trial.Rate = 97
	require.Equal(t, 10, share(2820))
	m.Trial = nil
	require.Zero(t, share(2830))
}

func TestLegacyCacheTrialRecovery(t *testing.T) {
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "q.db"), "", "")
	require.NoError(t, err)
	defer s.Close()
	p := monitorTestPlan()
	p.TimedCache = TimedCachePolicy{Minutes: 5, MinSamples: 20, Low: 85, Stop: 70}
	cfg, err := s.saveMonitor(MonitorEdit{Group: 8, Plan: &p})
	require.NoError(t, err)
	states := monitorStore{}
	batch := MonitorBatch{Revision: cfg.Revision, SameSource: true, Targets: map[string]MonitorTarget{}}
	for i, reason := range []string{"近 5 分钟续轮缓存率 80.09% 低于 85%（21 次请求）", "近 5 分钟续轮缓存率 61.34% 低于 70%（23 次请求）", "糖果题答错", "指纹不匹配"} {
		target := MonitorTarget{Plan: p, Target: Target{Point: Point{Group: 8, Account: int64(i + 1)}}, Members: []MonitorMember{{ID: int64(i + 1), Available: true}}, Available: true, History: CacheHistory{Through: 950, Samples: 100, Rate: 96}}
		batch.Targets[reason] = target
		states[reason] = &monitorState{SameSource: true, Row: MonitorRow{MonitorTarget: target, Reason: reason, ObserveSince: 600, Trial: &CacheTrial{Through: 960, Samples: 7}}}
	}
	require.NoError(t, put(s.db, "monitor", "current", 960, states))
	_, err = s.syncMonitors(batch, 1000)
	require.NoError(t, err)
	rows, err := s.monitorView()
	require.NoError(t, err)
	require.Len(t, rows, 4)
	for i, r := range rows {
		require.Equal(t, i == 0, r.CacheOnly)
		require.Equal(t, 7, r.Trial.Samples)
	}
}

func TestCacheOnlyBindingRestrictions(t *testing.T) {
	r := MonitorRow{MonitorTarget: MonitorTarget{Target: Target{Point: Point{Group: 27}}, Members: []MonitorMember{{ID: 1, Available: true}, {ID: 2, Available: true}}}, Demoted: true, CacheOnly: true, AccountFirst: map[int64]*AccountFirst{2: {RestoreAt: 120}}}
	states := monitorStore{"a": {Row: r}}
	require.Equal(t, map[int64]bool{1: true}, states.update().CacheOnly[27])
	row := &states["a"].Row
	row.Demoted, row.Trial = false, &CacheTrial{}
	require.Equal(t, map[int64]bool{1: true}, states.update().CacheOnly[27])
	row.VerifyFirst = true
	require.Empty(t, states.update().CacheOnly)
	row.stop(100, "failed")
	require.Empty(t, states.update().CacheOnly)
}
