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
	return MonitorPlan{Group: 8, Enabled: true, Model: "m", Protocol: "responses", Minutes: 10, CacheMin: 70, RestoreMinutes: 30, RetestMinutes: 5, CacheLowRounds: 3, CacheStopRounds: 3, FirstLowRounds: 3, FirstStopRounds: 3}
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
		func(v *MonitorPlan) { v.CacheLowRounds = 1 }, func(v *MonitorPlan) { v.FirstStopRounds = 0 },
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
func TestGroupMonitorRealCacheOnly(t *testing.T) {
	m := MonitorRow{MonitorTarget: MonitorTarget{Plan: monitorTestPlan()}}
	r := Result{Candy: "pass", Data: map[string]float64{"dubias": 100, "cache": 99}}
	low := &MonitorCache{Rate: 0, Peak: 0, Samples: 2, Minutes: 1}
	apply := func(at int64, c *MonitorCache) { m.finish(MonitorResult{Result: r, Cache: c}, at) }
	apply(1000, low)
	require.False(t, m.Demoted)
	apply(1600, &MonitorCache{Rate: 20, Peak: 70, Samples: 6, Minutes: 4})
	require.Zero(t, m.CacheLowCount)
	apply(2200, low)
	apply(2800, nil)
	require.False(t, m.Demoted)
	require.Zero(t, m.CacheLowCount)
	apply(3100, low)
	apply(3400, low)
	require.False(t, m.Demoted)
	apply(4000, low)
	require.True(t, m.Demoted)
	apply(4600, &MonitorCache{})
	require.True(t, m.Demoted)
	delete(r.Data, "dubias")
	apply(5200, &MonitorCache{Rate: 100, Samples: 10})
	require.False(t, m.Paused)
	require.True(t, m.Demoted)
	require.Equal(t, int64(5500), m.Next)
	r.Data["dubias"] = 0
	apply(5500, nil)
	require.True(t, m.Paused)
	r.Data["dubias"] = 100
	apply(5800, nil)
	require.True(t, m.Paused, "identity alone must not restore scheduling")
	r = fullMonitorPass("retest")
	apply(6100, nil)
	require.False(t, m.Paused)
	require.False(t, m.Demoted)
	require.Equal(t, int64(6100), m.ObserveSince)
	apply(6400, &MonitorCache{Rate: 70, Peak: 70, Samples: 2})
	require.False(t, m.Demoted)
	apply(7000, &MonitorCache{Rate: 66, Peak: 69, Samples: 24, Minutes: 10})
	require.False(t, m.Demoted)
	require.Equal(t, 1, m.CacheLowCount)
}
func TestGroupMonitorThresholdsAndReasons(t *testing.T) {
	p := monitorTestPlan()
	p.CacheStop, p.FirstMaxSeconds, p.FirstStopSeconds = 40, 2, 5
	for _, tc := range []struct {
		name            string
		traffic         MonitorCache
		paused, demoted bool
		reason          string
	}{
		{"no readings", MonitorCache{}, false, false, ""},
		{"limits inclusive", MonitorCache{Samples: 20, Minutes: 10, Rate: 70, Peak: 70, FirstMS: 2000, FirstMinutes: 10}, false, false, ""},
		{"cache at stop boundary", MonitorCache{Samples: 20, Minutes: 10, Rate: 40, Peak: 40}, false, true, "40.00% 低于 70%"},
		{"first without followups", MonitorCache{FirstMS: 5000, FirstMinutes: 10, BestFirstMS: 2500}, false, true, "5.000 秒高于 2 秒"},
		{"fast minute breaks window", MonitorCache{FirstMS: 7000, FirstMinutes: 10, BestFirstMS: 2000}, false, false, ""},
		{"first stop with cache demotion", MonitorCache{Samples: 10, Minutes: 10, Rate: 65, Peak: 69, FirstMS: 6000, FirstMinutes: 10, BestFirstMS: 5500}, true, false, "6.000 秒高于 5 秒"},
		{"real zero cache", MonitorCache{Samples: 10, Minutes: 10}, true, false, "0.00% 低于 40%"},
		{"both stop", MonitorCache{Samples: 15, Minutes: 10, Rate: 20, Peak: 30, FirstMS: 6100, FirstMinutes: 10, BestFirstMS: 6000}, true, false, "20.00% 低于 40%（连续 3 次），平均首字 6.100 秒高于 5 秒"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := MonitorRow{MonitorTarget: MonitorTarget{Plan: p}}
			for i := range 3 {
				require.False(t, m.Paused || m.Demoted)
				m.finish(MonitorResult{Result: fullMonitorPass("one"), Cache: &tc.traffic}, 1000+int64(i)*600)
			}
			require.Equal(t, tc.paused, m.Paused)
			require.Equal(t, tc.demoted, m.Demoted)
			require.Contains(t, m.Reason, tc.reason)
		})
	}
	m := MonitorRow{MonitorTarget: MonitorTarget{Plan: p}}
	apply := func(now int64, first float64) {
		m.finish(MonitorResult{Result: fullMonitorPass("active"), Cache: &MonitorCache{FirstMS: first, FirstMinutes: 1}}, now)
	}
	m.Plan.FirstLowRounds, m.Plan.FirstStopRounds = 2, 2
	apply(1000, 3100)
	apply(1600, 5200)
	require.True(t, m.Demoted)
	require.False(t, m.Paused, "a prior slow reading must not count towards the higher stop threshold")
	apply(2200, 5500)
	require.True(t, m.Paused)
	require.False(t, m.Demoted)
	require.Zero(t, m.RestoreAt)
}

func TestGroupMonitorTimedRestorationAndFullRetest(t *testing.T) {
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "quality.db"), "", "")
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	p := monitorTestPlan()
	p.RestoreMinutes, p.RetestMinutes = 3, 7
	p.CacheLowRounds, p.CacheStopRounds = 2, 2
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
	u := syncAt(390)
	traffic := &MonitorCache{Samples: 15, Minutes: 10, Rate: 50, Peak: 60}
	first := fullMonitorPass(u.Jobs[0].ID)
	require.Empty(t, complete(400, first, traffic).Actions)
	require.Empty(t, complete(401, first, traffic).Actions)
	require.Equal(t, 1, row().CacheLowCount)
	u = syncAt(1000)
	u = complete(1010, fullMonitorPass(u.Jobs[0].ID), &MonitorCache{Samples: 15, Minutes: 10, Rate: 50, Peak: 60})
	require.Equal(t, map[int64]string{1: MonitorLow, 2: MonitorLow}, u.Actions[p.Group])
	require.Equal(t, int64(1190), row().RestoreAt)
	require.NotEmpty(t, syncAt(1189).Actions)
	b.Slots = 0
	require.Empty(t, syncAt(1190).Actions, "restore even without traffic or a free probe slot")
	require.Equal(t, int64(1190), row().ObserveSince)
	b.Slots = 1
	require.Empty(t, syncAt(1789).Jobs)
	j := syncAt(1790).Jobs[0]
	require.Equal(t, int64(1190), j.ObserveSince)
	u = complete(1800, fullMonitorPass(j.ID), &MonitorCache{Samples: 20, Minutes: 10, Rate: 10, Peak: 20})
	require.Empty(t, u.Actions)
	require.Equal(t, 1, row().CacheLowCount)
	j = syncAt(2400).Jobs[0]
	u = complete(2410, fullMonitorPass(j.ID), &MonitorCache{Samples: 20, Minutes: 10, Rate: 10, Peak: 20})
	require.Equal(t, MonitorStop, u.Actions[p.Group][1])
	reason := row().Reason
	require.Contains(t, reason, "缓存率")
	next := int64(2830)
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

func TestGroupMonitorIndependentRounds(t *testing.T) {
	p := monitorTestPlan()
	p.CacheStop, p.FirstMaxSeconds, p.FirstStopSeconds = 40, 2, 5
	p.CacheLowRounds, p.FirstStopRounds = 4, 2
	m := MonitorRow{MonitorTarget: MonitorTarget{Plan: p}}
	apply := func(rate, ms float64) {
		m.finish(MonitorResult{Result: fullMonitorPass("ok"), Cache: &MonitorCache{Samples: 1000, Minutes: 10, Rate: rate, Peak: rate, FirstMS: ms, BestFirstMS: ms, FirstMinutes: 10}}, m.Next+1)
	}
	apply(10, 6000)
	apply(50, 2000)
	require.Zero(t, m.CacheStopCount)
	require.Zero(t, m.FirstLowCount)
	apply(30, 6000)
	require.False(t, m.Demoted || m.Paused)
	require.Equal(t, 3, m.CacheLowCount)
	apply(30, 2000)
	require.True(t, m.Demoted)
	require.Contains(t, m.Reason, "连续 4 次")
	apply(30, 2000)
	require.True(t, m.Paused)
	require.Contains(t, m.Reason, "连续 3 次")
	require.Zero(t, m.CacheStopCount)
}
