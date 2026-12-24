package qualityd

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	lmfpd "github.com/Ikaleio/dubias/sdk/go"
	"github.com/stretchr/testify/require"
)

func monitorTestPlan() MonitorPlan {
	return MonitorPlan{Group: 8, Enabled: true, Model: "m", Protocol: "responses", Minutes: 10, CacheMin: 70, RestoreMinutes: 30, RetestMinutes: 5, CacheLowPercent: 80, CacheStopPercent: 80, FirstLowPercent: 80, FirstStopPercent: 80}
}
func fullMonitorPass(id string) Result {
	return Result{ID: id, Candy: "pass", Turns: []Turn{{First: 500}, {First: 700}}, Data: map[string]float64{"dubias": 100, "success": 100, "cache": 80, "first": 600}}
}
func TestGroupMonitorSettings(t *testing.T) {
	c := Defaults()
	p := monitorTestPlan()
	var legacy MonitorPlan
	require.NoError(t, json.Unmarshal([]byte(`{"Group":8,"Enabled":true,"Model":"m","Protocol":"responses","Minutes":10,"CacheMin":70}`), &legacy))
	require.Equal(t, p, legacy)
	c.Monitors = []MonitorPlan{p}
	require.NoError(t, c.Validate())
	c.Monitors = append(c.Monitors, p)
	require.Error(t, c.Validate())
	for _, edit := range []func(*MonitorPlan){
		func(v *MonitorPlan) { v.CacheLowPercent = 101 }, func(v *MonitorPlan) { v.FirstStopPercent = 0 },
		func(v *MonitorPlan) { v.Minutes = 0 }, func(v *MonitorPlan) { v.CacheMin = 101 }, func(v *MonitorPlan) { v.Model = "*" }, func(v *MonitorPlan) { v.Protocol = "bad" },
		func(v *MonitorPlan) { v.RestoreMinutes = 0 }, func(v *MonitorPlan) { v.RetestMinutes = 10081 },
		func(v *MonitorPlan) { v.CacheStop = 70 }, func(v *MonitorPlan) { v.CacheStop = -1 },
		func(v *MonitorPlan) { v.FirstMaxSeconds = 3; v.FirstStopSeconds = 2 }, func(v *MonitorPlan) { v.FirstMaxSeconds = -1 },
	} {
		v := p
		edit(&v)
		c.Monitors = []MonitorPlan{v}
		require.Error(t, c.Validate())
	}
}
func TestGroupMonitorLeaseFailureAndRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "quality.db")
	s, err := Open(context.Background(), path, "", "")
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	p := monitorTestPlan()
	c := s.cfg
	c.Monitors = []MonitorPlan{p}
	require.NoError(t, s.save(c))
	target := MonitorTarget{Plan: p, Target: Target{Point: Point{Group: p.Group, Account: 1, Model: "m", Protocol: p.Protocol}}, Members: []MonitorMember{{ID: 1}, {ID: 2}}}
	batch := MonitorBatch{Targets: map[string]MonitorTarget{"private": target}, Slots: 4, Revision: s.cfg.Revision}
	syncAt := func(at int64) MonitorUpdate { u, e := s.syncMonitors(batch, at); require.NoError(t, e); return u }
	u := syncAt(1000)
	require.Len(t, u.Jobs, 1)
	require.Empty(t, syncAt(1001).Jobs)
	v := MonitorResult{Source: "private", Partial: true, Result: Result{ID: u.Jobs[0].ID, Candy: "wrong"}}
	u, err = s.completeMonitor(v, 1010)
	require.NoError(t, err)
	require.Equal(t, map[int64]string{1: MonitorStop, 2: MonitorStop}, u.Actions[8])
	require.Empty(t, u.Actions[9])
	require.Len(t, u.Running, 1)
	v.Partial = false
	v.Result.Data = map[string]float64{"dubias": 100}
	_, err = s.completeMonitor(v, 1030)
	require.NoError(t, err)
	require.NoError(t, s.Close())
	s, err = Open(context.Background(), path, "", "")
	require.NoError(t, err)
	require.Empty(t, syncAt(1309).Jobs)
	u = syncAt(1310)
	require.Len(t, u.Jobs, 1)
	require.True(t, u.Jobs[0].Recovery)
	v.Result = Result{ID: u.Jobs[0].ID, Candy: "pass", Dubias: &DubiasResult{Status: "目标模型未收录"}}
	u, err = s.completeMonitor(v, 1320)
	require.NoError(t, err)
	require.Equal(t, MonitorStop, u.Actions[8][1])
	u = syncAt(1620)
	require.Len(t, u.Jobs, 1)
	v.Result = fullMonitorPass(u.Jobs[0].ID)
	u, err = s.completeMonitor(v, 1630)
	require.NoError(t, err)
	require.Empty(t, u.Actions)
	v.Result.Candy = "wrong"
	u, err = s.completeMonitor(v, 1632)
	require.NoError(t, err)
	require.Empty(t, u.Actions, "late result")
	rows, err := s.monitorView()
	require.NoError(t, err)
	raw, _ := json.Marshal(rows)
	require.NotContains(t, string(raw), "private")
	u = syncAt(2230)
	require.Len(t, u.Jobs, 1)
	v.Result.ID = u.Jobs[0].ID
	batch.Targets = nil
	require.Empty(t, syncAt(2232).Running)
	u, err = s.completeMonitor(v, 2233)
	require.NoError(t, err)
	require.Empty(t, u.Actions)
}
func TestGroupMonitorRecentValidRounds(t *testing.T) {
	p := monitorTestPlan()
	p.CacheStop, p.FirstMaxSeconds, p.FirstStopSeconds = 40, 2, 5
	m := MonitorRow{MonitorTarget: MonitorTarget{Plan: p}}
	apply := func(c *MonitorCache) { m.finish(MonitorResult{Result: fullMonitorPass("ok"), Cache: c}, m.Next+1) }
	good := &MonitorCache{Samples: 10, Rate: 70, FirstMS: 2000}
	bad := &MonitorCache{Samples: 5000, Minutes: 10, Rate: 0, Peak: 95, FirstMS: 5000, BestFirstMS: 500}
	for i := range 19 {
		if i%5 == 0 {
			apply(good)
		} else {
			apply(bad)
		}
		apply(nil)
		require.False(t, m.Paused || m.Demoted)
	}
	require.Len(t, m.CacheWindow.Values, 19)
	apply(&MonitorCache{FirstMS: 5000})
	require.True(t, m.Demoted)
	require.Equal(t, 80, m.FirstWindow.Low)
	require.Zero(t, m.FirstWindow.Stop)
	require.Contains(t, m.Reason, "平均首字高于 2 秒的占比 80%")
	require.Len(t, m.CacheWindow.Values, 19)
	apply(bad)
	require.True(t, m.Paused)
	require.False(t, m.Demoted)
	require.Contains(t, m.Reason, "续轮缓存率低于 40%的占比 80%")
	apply(nil)
	require.False(t, m.Paused)
	require.Empty(t, m.FirstWindow.Values)
	require.Empty(t, m.CacheWindow.Values)
	apply(bad)
	require.False(t, m.Paused || m.Demoted)
}

func TestGroupMonitorWindowEvictsOldest(t *testing.T) {
	p := monitorTestPlan()
	p.CacheStop, p.FirstMaxSeconds, p.FirstStopSeconds = 40, 2, 5
	p.CacheLowPercent, p.FirstLowPercent, p.FirstStopPercent = 90, 95, 85
	m := MonitorRow{MonitorTarget: MonitorTarget{Plan: p}}
	apply := func(rate, ms float64) {
		m.finish(MonitorResult{Result: fullMonitorPass("active"), Cache: &MonitorCache{Samples: 1, Rate: rate, FirstMS: ms}}, m.Next+1)
	}
	for range 5 {
		apply(70, 2000)
	}
	for range 15 {
		apply(40, 6000)
	}
	require.Equal(t, 75, m.CacheWindow.Low)
	require.Zero(t, m.CacheWindow.Stop)
	require.False(t, m.Paused || m.Demoted)
	apply(40, 6000)
	require.Len(t, m.FirstWindow.Values, 20)
	require.Equal(t, 80, m.FirstWindow.Stop)
	require.False(t, m.Paused || m.Demoted)
	apply(40, 6000)
	require.True(t, m.Paused)
	require.Contains(t, m.Reason, "85%（阈值 85%）")
}
func TestGroupMonitorFullWindowBeforeAction(t *testing.T) {
	p := monitorTestPlan()
	p.CacheStop, p.FirstStopSeconds = 40, 4
	m := MonitorRow{MonitorTarget: MonitorTarget{Plan: p}}
	for i := range 20 {
		require.False(t, m.Paused || m.Demoted)
		m.finish(MonitorResult{Result: fullMonitorPass("ok"), Cache: &MonitorCache{Samples: 100, Rate: 0, FirstMS: 4500}}, int64(i)*600)
	}
	require.True(t, m.Paused)
	require.Contains(t, m.Reason, "缓存率")
	require.Contains(t, m.Reason, "平均首字")
	require.Zero(t, m.RestoreAt)
}

func TestGroupMonitorTimedRestorationAndFullRetest(t *testing.T) {
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "quality.db"), "", "")
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	p := monitorTestPlan()
	p.RestoreMinutes, p.RetestMinutes = 3, 7
	p.Minutes = 1
	p.CacheStop, p.FirstStopSeconds = 40, 4
	c := s.cfg
	c.Monitors = []MonitorPlan{p}
	require.NoError(t, s.save(c))
	target := MonitorTarget{Plan: p, Target: Target{Point: Point{Group: p.Group, Account: 1, Model: p.Model, Protocol: p.Protocol}}, Members: []MonitorMember{{ID: 1}, {ID: 2}}}
	b := MonitorBatch{Revision: s.cfg.Revision, Slots: 1, Targets: map[string]MonitorTarget{"source": target}}
	syncAt := func(at int64) MonitorUpdate {
		t.Helper()
		u, e := s.syncMonitors(b, at)
		require.NoError(t, e)
		return u
	}
	complete := func(at int64, r Result, traffic *MonitorCache) MonitorUpdate {
		t.Helper()
		u, e := s.completeMonitor(MonitorResult{Source: "source", Result: r, Cache: traffic}, at)
		require.NoError(t, e)
		return u
	}
	row := func() MonitorRow {
		t.Helper()
		rows, e := s.monitorView()
		require.NoError(t, e)
		require.Len(t, rows, 1)
		return rows[0]
	}
	traffic := &MonitorCache{Samples: 15, Rate: 50, Peak: 60}
	var u MonitorUpdate
	for i := range 20 {
		at := int64(1000 + i*70)
		j := syncAt(at).Jobs[0]
		r := fullMonitorPass(j.ID)
		u = complete(at+10, r, traffic)
		if i < 19 {
			require.Empty(t, u.Actions)
		}
		complete(at+11, r, traffic)
		require.Len(t, row().CacheWindow.Values, i+1)
	}
	require.Equal(t, map[int64]string{1: MonitorLow, 2: MonitorLow}, u.Actions[p.Group])
	restore := int64(2520)
	require.Equal(t, restore, row().RestoreAt)
	b.Slots = 0
	c = s.cfg
	c.Monitors = []MonitorPlan{p}
	c.Monitors[0].RetryDubias = true
	require.NoError(t, s.save(c))
	b.Revision = s.cfg.Revision
	target.Plan = c.Monitors[0]
	b.Targets["source"] = target
	require.NotEmpty(t, syncAt(restore-1).Actions)
	require.Len(t, row().CacheWindow.Values, 20)
	require.True(t, row().Plan.RetryDubias)
	require.Empty(t, syncAt(restore).Actions)
	require.Empty(t, row().CacheWindow.Values)
	b.Slots = 1
	require.Empty(t, syncAt(restore+59).Jobs)
	var j MonitorJob
	for i := range 20 {
		at := restore + 60 + int64(i*70)
		j = syncAt(at).Jobs[0]
		require.Equal(t, restore, j.ObserveSince)
		u = complete(at+10, fullMonitorPass(j.ID), &MonitorCache{Samples: 20, Rate: 10})
		if i < 19 {
			require.Empty(t, u.Actions)
		}
	}
	require.Equal(t, MonitorStop, u.Actions[p.Group][1])
	reason := row().Reason
	require.Contains(t, reason, "缓存率")
	next := int64(4340)
	for _, change := range []func(*Result){
		func(r *Result) { r.Turns = nil }, func(r *Result) { r.Error = "timeout" },
		func(r *Result) { delete(r.Data, "cache") }, func(r *Result) { r.Data["cache"] = 39 },
		func(r *Result) { delete(r.Data, "first") }, func(r *Result) { r.Data["first"] = 4001 },
		func(r *Result) { r.Candy = "wrong" }, func(r *Result) { delete(r.Data, "dubias") },
	} {
		require.Empty(t, syncAt(next-1).Jobs)
		j = syncAt(next).Jobs[0]
		require.True(t, j.Recovery)
		r := fullMonitorPass(j.ID)
		change(&r)
		u = complete(next+10, r, nil)
		require.Equal(t, MonitorStop, u.Actions[p.Group][1])
		require.Equal(t, reason, row().Reason)
		require.NotEmpty(t, row().Note)
		next += 430
	}
	j = syncAt(next).Jobs[0]
	u = complete(next+10, fullMonitorPass(j.ID), &MonitorCache{Samples: 20, Minutes: 10, Rate: 0})
	require.Empty(t, u.Actions)
	require.Equal(t, next+10, row().ObserveSince)
	require.Nil(t, row().Cache)
	j = syncAt(next + 610).Jobs[0]
	require.False(t, j.Recovery)
	require.Equal(t, next+10, j.ObserveSince)
	complete(next+620, fullMonitorPass(j.ID), nil)
	require.NotZero(t, row().ObserveSince, "missing fresh traffic is not an improvement")
	j = syncAt(next + 1220).Jobs[0]
	complete(next+1230, fullMonitorPass(j.ID), &MonitorCache{Samples: 8, Rate: 80, Peak: 85, FirstMS: 200})
	require.NotZero(t, row().ObserveSince)
	for i := range 19 {
		at := next + 1290 + int64(i*70)
		j = syncAt(at).Jobs[0]
		complete(at+10, fullMonitorPass(j.ID), &MonitorCache{Samples: 8, Rate: 80, FirstMS: 200})
	}
	require.Zero(t, row().ObserveSince)
	require.Empty(t, row().Reason)
}

func TestGroupMonitorProbeOrder(t *testing.T) {
	for _, tc := range []struct {
		name            string
		wrong, recovery bool
		calls           int
	}{{"normal", false, false, 5}, {"fail", true, false, 4}, {"recovery", false, true, 6}, {"failed recovery", true, true, 4}} {
		t.Run(tc.name, func(t *testing.T) {
			calls, early := 0, 0
			mockDubias(t, func(outputs []lmfpd.Output, strict bool) (*lmfpd.Analysis, error) {
				prob := .96
				return &lmfpd.Analysis{Decision: "scored", UsedOutputs: 3, Probability: &prob, Results: []lmfpd.AnalysisResult{{Model: "m", Probability: &prob}}}, nil
			}, func(req *http.Request) (*http.Response, error) {
				calls++
				answer := "private"
				if calls == 1 {
					answer = "<final_answer>1</final_answer>"
					if tc.wrong {
						answer = "<final_answer>2</final_answer>"
					}
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"` + answer + `"}}],"usage":{"prompt_tokens":2000,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":1600}}}`))}, nil
			})
			in := Input{URL: "https://example.invalid", Key: "test", Prompt: "candy?", Answer: "1", Job: Job{Plan: Plan{Protocol: "chat", Model: "m", Tokens: 2048, Rounds: 1}}}
			r := MonitorProbe(context.Background(), in, tc.recovery, func(v Result) { early = calls; require.Equal(t, "wrong", v.Candy) })
			require.Equal(t, tc.calls, calls)
			require.Equal(t, tc.calls, r.Calls)
			require.Equal(t, 100., r.Data["dubias"])
			require.Len(t, r.Turns, tc.calls-4)
			if tc.recovery && !tc.wrong {
				require.Equal(t, 80., r.Data["cache"])
				require.Empty(t, monitorTestPlan().recoveryFailure(r))
			}
			if tc.wrong {
				require.Equal(t, 1, early)
			} else {
				require.Zero(t, early)
			}
		})
	}
}
