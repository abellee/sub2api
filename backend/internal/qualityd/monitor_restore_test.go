package qualityd

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMonitorTemporaryRestoreKeepsMonitoring(t *testing.T) {
	path := filepath.Join(t.TempDir(), "quality.db")
	s, err := Open(t.Context(), path, "", "")
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	p := monitorTestPlan()
	p.Minutes, p.FirstMaxSeconds = 1, 5
	cfg := s.cfg
	cfg.Monitors = []MonitorPlan{p}
	require.NoError(t, s.save(cfg))
	target := MonitorTarget{Plan: p, Target: Target{Point: Point{Group: 8, Account: 1, Model: p.Model, Protocol: p.Protocol}}, Members: []MonitorMember{{ID: 1}, {ID: 2}}}
	batch := MonitorBatch{Revision: s.cfg.Revision, IndependentTraffic: true, Targets: map[string]MonitorTarget{"a": target}, Slots: 1}
	u, err := s.syncMonitors(batch, 600)
	require.NoError(t, err)
	in := MonitorRestore{Group: 8, Account: 2, Minutes: 3}
	_, err = s.restoreMonitor(in, 601)
	require.Error(t, err, "healthy member")
	_, err = s.completeMonitor(MonitorResult{Source: "a", Result: Result{ID: u.Jobs[0].ID, Candy: "wrong"}}, 605)
	require.NoError(t, err)
	for _, invalid := range []MonitorRestore{{Group: 8, Account: 2}, {Group: 8, Account: 2, Minutes: 10081}, {Group: 9, Account: 2, Minutes: 1}, {Group: 8, Account: 3, Minutes: 1}} {
		_, err = s.restoreMonitor(invalid, 606)
		require.Error(t, err)
	}
	u, err = s.restoreMonitor(in, 610)
	require.NoError(t, err)
	require.Equal(t, map[int64]int64{2: 790}, u.TemporaryUntil[8])
	_, err = s.restoreMonitor(in, 611)
	require.Error(t, err)
	require.NoError(t, s.Close())
	s, err = Open(t.Context(), path, "", "")
	require.NoError(t, err)
	u, err = s.syncMonitors(batch, 670)
	require.NoError(t, err)
	require.Len(t, u.Jobs, 1)
	require.True(t, u.Jobs[0].Recovery)
	require.Len(t, u.Traffic, 1)
	reading := TrafficReading{TrafficRequest: u.Traffic[0], Rounds: []MonitorCache{{Samples: 4, Rate: 82, FirstMS: 2000}}, AccountMS: map[int64][]int64{2: {2000}}}
	u, err = s.recordTraffic(TrafficBatch{Revision: batch.Revision, Readings: []TrafficReading{reading}}, 671)
	require.NoError(t, err)
	require.Len(t, u.Running, 1)
	rows, err := s.monitorView()
	require.NoError(t, err)
	require.Equal(t, []float64{82}, rows[0].CacheWindow.Values)
	require.Equal(t, []float64{2}, rows[0].AccountFirst[2].Window.Values)
	require.Equal(t, int64(790), rows[0].TemporaryUntil[2])
	u, err = s.completeMonitor(MonitorResult{Source: "a", Result: Result{ID: u.Running[0], Candy: "wrong"}}, 672)
	require.NoError(t, err)
	require.Equal(t, int64(790), u.TemporaryUntil[8][2])
	require.Equal(t, MonitorStop, u.Actions[8][1])
	u, err = s.syncMonitors(batch, 733)
	require.NoError(t, err)
	u, err = s.completeMonitor(MonitorResult{Source: "a", Result: fullMonitorPass(u.Jobs[0].ID)}, 734)
	require.NoError(t, err)
	require.Equal(t, MonitorTrial, u.Actions[8][2])
	require.Equal(t, int64(790), u.TemporaryUntil[8][2])
	u, err = s.syncMonitors(batch, 790)
	require.NoError(t, err)
	require.Empty(t, u.TemporaryUntil)
	require.Equal(t, MonitorTrial, u.Actions[8][2], "the latest result replaces the old stop")
}

func TestMonitorTemporaryRestoreRemovedWithMember(t *testing.T) {
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "quality.db"), "", "")
	require.NoError(t, err)
	defer s.Close()
	p := monitorTestPlan()
	p.Errors.Enabled = true
	cfg := s.cfg
	cfg.Monitors = []MonitorPlan{p}
	require.NoError(t, s.save(cfg))
	target := MonitorTarget{Plan: p, Target: Target{Point: Point{Group: 8, Account: 1}}, Members: []MonitorMember{{ID: 1}, {ID: 2}}}
	batch := MonitorBatch{Revision: s.cfg.Revision, Targets: map[string]MonitorTarget{"a": target}}
	_, err = s.syncMonitors(batch, 600)
	require.NoError(t, err)
	_, err = s.restoreMonitor(MonitorRestore{Group: 8, Account: 2, Minutes: 60, ErrorLimited: true}, 601)
	require.NoError(t, err)
	target.Members = target.Members[:1]
	batch.Targets["a"] = target
	u, err := s.syncMonitors(batch, 602)
	require.NoError(t, err)
	require.Empty(t, u.TemporaryUntil)
}
