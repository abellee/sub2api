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
	return MonitorPlan{Loss: LossPolicy{Minutes: 60, Interval: 5}, TimedCache: TimedCachePolicy{Minutes: 10, MinSamples: 20}, Errors: DefaultErrorPolicy(), Group: 8, Enabled: true, Model: "m", Protocol: "responses", Minutes: 10, CacheMin: 70, RestoreMinutes: 30, RetestMinutes: 5, CacheLowPercent: 80, CacheStopPercent: 80, FirstLowPercent: 80, FirstStopPercent: 80}
}
func fullMonitorPass(id string) Result {
	return Result{ID: id, Candy: "pass", Turns: []Turn{{First: 600}}, Data: map[string]float64{"dubias": 100, "success": 100, "first": 600}}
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
		func(v *MonitorPlan) { v.Errors.FirstSuccesses = 0 }, func(v *MonitorPlan) { v.Errors.Steps[1].PriorityPercent = 5 }, func(v *MonitorPlan) { v.Errors.BackoffSamples = 100 }, func(v *MonitorPlan) { v.Errors.CooldownSeconds = -1 },
		func(v *MonitorPlan) { v.CacheLowPercent = 101 }, func(v *MonitorPlan) { v.FirstStopPercent = 0 },
		func(v *MonitorPlan) { v.Minutes = 0 }, func(v *MonitorPlan) { v.CacheMin = 101 }, func(v *MonitorPlan) { v.Model = "*" }, func(v *MonitorPlan) { v.Protocol = "bad" },
		func(v *MonitorPlan) { v.RestoreMinutes = 0 }, func(v *MonitorPlan) { v.RetestMinutes = 10081 },
		func(v *MonitorPlan) { v.Loss.Minutes = 0 }, func(v *MonitorPlan) { v.Loss.Minutes = 10081 },
		func(v *MonitorPlan) { v.Loss.Interval = -1 }, func(v *MonitorPlan) { v.Loss.Interval = 10081 },
		func(v *MonitorPlan) { v.TimedCache.Minutes = 0 }, func(v *MonitorPlan) { v.TimedCache.Minutes = 1441 },
		func(v *MonitorPlan) { v.TimedCache.MinSamples = 0 }, func(v *MonitorPlan) { v.TimedCache.Low = 101 },
		func(v *MonitorPlan) { v.TimedCache.Stop = -1 }, func(v *MonitorPlan) { v.TimedCache.Low, v.TimedCache.Stop = 60, 60 },
		func(v *MonitorPlan) { v.CacheStop = 70 }, func(v *MonitorPlan) { v.CacheStop = -1 },
		func(v *MonitorPlan) { v.FirstMaxSeconds = 3; v.FirstStopSeconds = 2 }, func(v *MonitorPlan) { v.FirstMaxSeconds = -1 },
	} {
		v := p
		edit(&v)
		c.Monitors = []MonitorPlan{v}
		require.Error(t, c.Validate())
	}
}
func TestGroupMonitorOAuthSharesDueChecks(t *testing.T) {
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "quality.db"), "", "")
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	cfg := s.cfg
	a, b := monitorTestPlan(), monitorTestPlan()
	b.Group, b.Minutes = 9, 2
	cfg.Monitors = []MonitorPlan{a, b}
	require.NoError(t, s.save(cfg))
	batch := MonitorBatch{Revision: s.cfg.Revision, Slots: 1, Targets: map[string]MonitorTarget{}}
	for key, plan := range map[string]MonitorPlan{"a": a, "b": b} {
		batch.Targets[key] = MonitorTarget{Plan: plan, Target: Target{Point: Point{Group: plan.Group}}, Members: []MonitorMember{{ID: 2}}, Issue: "passive"}
	}
	u, err := s.syncMonitors(batch, 1000)
	require.NoError(t, err)
	require.Empty(t, u.Jobs)
	for key, r := range batch.Targets {
		r.OAuth, r.Available, r.Issue, r.Account, r.Model, r.Protocol = true, true, "", 2, "m", "responses"
		batch.Targets[key] = r
	}
	u, err = s.syncMonitors(batch, 1010)
	require.NoError(t, err)
	require.Len(t, u.Jobs, 1)
	job := u.Jobs[0]
	_, err = s.completeMonitor(MonitorResult{Source: job.Source, Result: fullMonitorPass(job.ID)}, 1020)
	require.NoError(t, err)
	states, err := s.monitorStore()
	require.NoError(t, err)
	for key, v := range states {
		require.False(t, v.Row.Running)
		require.NotNil(t, v.Row.Last)
		require.Equal(t, batch.Targets[key].Group, v.Row.Last.Group)
		require.Equal(t, int64(1020+60*v.Row.Plan.Minutes), v.Row.Next)
	}
	u, err = s.syncMonitors(batch, 1140)
	require.NoError(t, err)
	require.Len(t, u.Jobs, 1)
	require.Equal(t, "b", u.Jobs[0].Source)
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
	require.Equal(t, map[int64]string{1: MonitorTrial, 2: MonitorTrial}, u.Actions[8])
	v.Result.Candy = "wrong"
	u, err = s.completeMonitor(v, 1632)
	require.NoError(t, err)
	require.Equal(t, MonitorTrial, u.Actions[8][1], "late result")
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
	require.Equal(t, MonitorTrial, syncAt(restore).Actions[p.Group][1])
	require.Zero(t, row().Trial.Samples)
	pass := TrafficReading{TrafficRequest: TrafficRequest{Source: "source", Since: restore, Step: 60, WindowFrom: restore, WindowThrough: restore + 60}, Window: &MonitorCache{Samples: 20}, WindowTokens: 2000, WindowHits: 1900}
	restore += 60
	u, err = s.recordTraffic(TrafficBatch{Revision: b.Revision, Readings: []TrafficReading{pass}}, restore)
	require.NoError(t, err)
	require.Empty(t, u.Actions)
	require.Nil(t, row().Trial)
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
	next := int64(4400)
	for _, change := range []func(*Result){
		func(r *Result) { r.Turns = nil }, func(r *Result) { r.Error = "timeout" },
		func(r *Result) { r.Data["success"] = 0 },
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
	require.Equal(t, MonitorTrial, u.Actions[p.Group][1])
	require.Equal(t, next+10, row().ObserveSince)
	require.Nil(t, row().Cache)
	require.Zero(t, row().Trial.Samples)
	b.IndependentTraffic = true
	u = syncAt(next + 610)
	require.False(t, u.Jobs[0].Recovery)
	require.Equal(t, next+10, u.Jobs[0].ObserveSince)
	complete(next+620, fullMonitorPass(u.Jobs[0].ID), nil)
	require.NotZero(t, row().ObserveSince, "missing fresh traffic is not an improvement")
	require.Len(t, u.Traffic, 1)
	r := TrafficReading{TrafficRequest: u.Traffic[0], Window: &MonitorCache{Samples: 20}, WindowTokens: 10000, WindowHits: 7000}
	u, err = s.recordTraffic(TrafficBatch{Revision: b.Revision, Readings: []TrafficReading{r}}, next+621)
	require.NoError(t, err)
	require.Empty(t, u.Actions)
	require.Nil(t, row().Trial)
	require.Empty(t, row().CacheWindow.Values)
	require.Equal(t, next+621, row().ObserveSince)
	b.Slots = 0
	u = syncAt(next + 1821)
	require.Len(t, u.Traffic, 1)
	r = TrafficReading{TrafficRequest: u.Traffic[0], Rounds: make([]MonitorCache, 20)}
	for i := range r.Rounds {
		r.Rounds[i] = MonitorCache{Samples: 8, Rate: 80, FirstMS: 200}
	}
	_, err = s.recordTraffic(TrafficBatch{Revision: b.Revision, Readings: []TrafficReading{r}}, next+1822)
	require.NoError(t, err)
	require.Zero(t, row().ObserveSince)
	require.Empty(t, row().Reason)
}

func TestGroupMonitorProbeOrder(t *testing.T) {
	for _, tc := range []struct {
		name  string
		wrong bool
		calls int
	}{{"pass", false, 5}, {"fail", true, 4}} {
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
			r := MonitorProbe(context.Background(), in, func(v Result) { early = calls; require.Equal(t, "wrong", v.Candy) })
			require.Equal(t, tc.calls, calls)
			require.Equal(t, tc.calls, r.Calls)
			require.Equal(t, 100., r.Data["dubias"])
			require.Len(t, r.Turns, tc.calls-4)
			require.NotContains(t, r.Data, "cache")
			if tc.wrong {
				require.Equal(t, 1, early)
			} else {
				require.Zero(t, early)
				require.Empty(t, monitorTestPlan().recoveryFailure(r))
			}
		})
	}
}

func TestMonitorIndependentTrafficAndLastSource(t *testing.T) {
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "q.db"), "", "")
	require.NoError(t, err)
	defer s.Close()
	p := monitorTestPlan()
	p.Minutes = 2
	p.CacheStop = 40
	c, err := s.saveMonitor(MonitorEdit{Group: 8, Plan: &p})
	require.NoError(t, err)
	b := MonitorBatch{IndependentTraffic: true, Revision: c.Revision, Slots: 0, Targets: map[string]MonitorTarget{}}
	for i, key := range []string{"a", "b"} {
		id := int64(i + 1)
		b.Targets[key] = MonitorTarget{Plan: p, Available: true, Target: Target{Point: Point{Account: id, Group: 8, Model: p.Model, Protocol: p.Protocol}}, Members: []MonitorMember{{ID: id}, {ID: id + 10}}}
	}
	syncAt := func(at int64) MonitorUpdate { u, e := s.syncMonitors(b, at); require.NoError(t, e); return u }
	require.Empty(t, syncAt(600).Traffic)
	require.Empty(t, syncAt(719).Traffic)
	u := syncAt(3000)
	require.Len(t, u.Traffic, 2)
	require.Empty(t, u.Jobs)
	readings := TrafficBatch{Revision: c.Revision}
	for _, req := range u.Traffic {
		require.Equal(t, int64(600), req.From)
		require.Equal(t, int64(3000), req.Through)
		values := make([]MonitorCache, 20)
		for i := range values {
			values[i] = MonitorCache{Samples: 2, Rate: 1}
		}
		readings.Readings = append(readings.Readings, TrafficReading{TrafficRequest: req, Rounds: values})
	}
	b.Slots = 4
	u = syncAt(3001)
	require.Len(t, u.Jobs, 2)
	u, err = s.recordTraffic(readings, 3002)
	require.NoError(t, err)
	require.Empty(t, u.Running)
	require.Len(t, u.Actions[8], 2)
	require.Equal(t, MonitorStop, u.Actions[8][b.Targets[readings.Readings[0].Source].Account])
	rows, err := s.monitorView()
	require.NoError(t, err)
	require.NotEqual(t, rows[0].Warning, rows[1].Warning)
	for _, r := range rows {
		require.NotEqual(t, r.Warning, r.Paused)
		require.Len(t, r.CacheWindow.Values, 20)
	}
	require.Empty(t, syncAt(3100).Traffic)
	u = syncAt(3302)
	require.Len(t, u.Jobs, 2)
	require.True(t, u.Jobs[0].Recovery)
	u, err = s.completeMonitor(MonitorResult{Source: u.Jobs[0].Source, Result: fullMonitorPass(u.Jobs[0].ID)}, 3320)
	require.NoError(t, err)
	require.Len(t, u.Actions[8], 2)
	require.Equal(t, MonitorStop, u.Actions[8][2])
	u, err = s.recordTraffic(readings, 3321)
	require.NoError(t, err)
	require.Empty(t, u.Actions[8][1])
	rows, err = s.monitorView()
	require.NoError(t, err)
	require.Empty(t, rows[0].CacheWindow.Values)
	require.False(t, rows[1].Warning)
	require.True(t, rows[0].Trial.Unrestricted)
}

func TestMonitorTimedCache(t *testing.T) {
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "q.db"), "", "")
	require.NoError(t, err)
	defer s.Close()
	p := monitorTestPlan()
	p.TimedCache = TimedCachePolicy{Minutes: 5, MinSamples: 3, Low: 70, Stop: 40}
	c, err := s.saveMonitor(MonitorEdit{Group: 8, Plan: &p})
	require.NoError(t, err)
	b := MonitorBatch{IndependentTraffic: true, Revision: c.Revision, Targets: map[string]MonitorTarget{}}
	for i, key := range []string{"a", "b"} {
		id := int64(i + 1)
		b.Targets[key] = MonitorTarget{Plan: p, Available: true, Target: Target{Point: Point{Group: 8, Account: id}}, Members: []MonitorMember{{ID: id}, {ID: id + 10}}}
	}
	syncAt := func(now int64) MonitorUpdate {
		u, err := s.syncMonitors(b, now)
		require.NoError(t, err)
		return u
	}
	record := func(req TrafficRequest, samples int, rate float64) MonitorUpdate {
		reading := TrafficReading{TrafficRequest: req, Window: &MonitorCache{Samples: samples, Rate: rate}}
		u, err := s.recordTraffic(TrafficBatch{Revision: c.Revision, Readings: []TrafficReading{reading}}, req.WindowThrough+2)
		require.NoError(t, err)
		return u
	}
	request := func(now int64, source string) TrafficRequest {
		for _, r := range syncAt(now).Traffic {
			if r.Source == source {
				return r
			}
		}
		t.Fatalf("missing request for %s at %d", source, now)
		return TrafficRequest{}
	}
	initial := request(1201, "a")
	require.Equal(t, int64(900), initial.WindowFrom)
	require.Equal(t, int64(1200), initial.WindowThrough)
	require.Equal(t, initial.From, initial.Through)
	require.Empty(t, record(initial, 2, 0).Actions)
	require.Empty(t, record(initial, 3, 0).Actions, "duplicate window")
	require.Len(t, syncAt(1259).Traffic, 1)
	require.Empty(t, record(request(1260, "a"), 3, 70).Actions)
	u := record(request(1320, "a"), 3, 40)
	require.Equal(t, map[int64]string{1: MonitorLow, 11: MonitorLow}, u.Actions[8])
	rows, err := s.monitorView()
	require.NoError(t, err)
	require.Empty(t, rows[0].CacheWindow.Values)
	require.Contains(t, rows[0].Reason, "近 5 分钟续轮缓存率 40.00% 低于 70%")
	require.Equal(t, int64(1322+30*60), rows[0].RestoreAt)
	require.Equal(t, MonitorLow, record(request(1380, "a"), 0, 0).Actions[8][1])
	require.Empty(t, record(request(1440, "a"), 3, 70).Actions)
	next := request(1500, "a")
	require.Equal(t, int64(1442), next.WindowFrom)
	u = record(next, 3, 0)
	require.Equal(t, MonitorLow, u.Actions[8][1])
	require.Equal(t, MonitorLow, record(request(1500, "b"), 3, 35).Actions[8][2])
	u = record(request(1560, "a"), 3, 0)
	require.Equal(t, map[int64]string{1: MonitorStop, 11: MonitorStop, 2: MonitorLow, 12: MonitorLow}, u.Actions[8])
	u = record(request(1560, "b"), 3, 35)
	require.Equal(t, map[int64]string{1: MonitorStop, 11: MonitorStop}, u.Actions[8])
	rows, err = s.monitorView()
	require.NoError(t, err)
	require.True(t, rows[1].Warning)
	require.Empty(t, syncAt(1620).Traffic)
	b.Slots = 1
	u = syncAt(1862)
	require.Len(t, u.Jobs, 1)
	job := u.Jobs[0]
	require.True(t, job.Recovery)
	// An older bridge can still report a second direct turn during an upgrade.
	probe := fullMonitorPass(job.ID)
	probe.Turns = append(probe.Turns, Turn{First: 600})
	probe.Data["cache"] = 0
	u, err = s.completeMonitor(MonitorResult{Source: job.Source, Result: probe}, 1864)
	require.NoError(t, err)
	require.Equal(t, MonitorStop, u.Actions[8][2])
	rows, err = s.monitorView()
	require.NoError(t, err)
	require.NotNil(t, rows[0].Trial)
	require.True(t, rows[0].Trial.Unrestricted)
	require.Zero(t, rows[0].Trial.Samples)
	require.Equal(t, "等待真实续轮请求验证缓存率", rows[0].Note)
}

func TestMonitorTimedCacheAndRounds(t *testing.T) {
	p := monitorTestPlan()
	p.CacheMin = 0
	p.TimedCache = TimedCachePolicy{Minutes: 2, MinSamples: 5, Stop: 40}
	m := MonitorRow{MonitorTarget: MonitorTarget{Plan: p}}
	r, ok := m.trafficRequest("only", 1200)
	require.True(t, ok)
	require.Equal(t, r.From, r.Through)
	require.Equal(t, int64(1080), r.WindowFrom)
	m.TimedCache = TimedCacheReading{Through: 1200, Samples: 5, Rate: 40}
	m.evaluateTraffic(1205, false)
	require.False(t, m.Paused || m.Demoted)
	_, ok = m.trafficRequest("only", 1206)
	require.False(t, ok)
	m.Plan.CacheMin, m.Plan.CacheStop = 70, 30
	m.Plan.TimedCache.Low = 80
	m.Cache = &MonitorCache{Samples: 10, Rate: 20}
	for range 19 {
		m.evaluateTraffic(1210, true)
	}
	require.True(t, m.Demoted)
	m.evaluateTraffic(1210, false)
	require.Len(t, m.CacheWindow.Values, 19)
	m.evaluateTraffic(1210, true)
	require.True(t, m.Paused, "20-round stop overrides timed demotion")
	require.False(t, m.Demoted)
	require.Contains(t, m.Reason, "近 20 轮")
	m.observe(1255, "")
	require.Zero(t, m.TimedCache.Through)
	_, ok = m.trafficRequest("only", 1258)
	require.False(t, ok)
	r, ok = m.trafficRequest("only", 1260)
	require.True(t, ok)
	require.Equal(t, int64(1255), r.WindowFrom)
}

func TestMonitorStaggerAndTrafficIdempotency(t *testing.T) {
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "q.db"), "", "")
	require.NoError(t, err)
	defer s.Close()
	p := monitorTestPlan()
	p.Minutes = 1
	c, err := s.saveMonitor(MonitorEdit{Group: 8, Plan: &p})
	require.NoError(t, err)
	b := MonitorBatch{IndependentTraffic: true, Revision: c.Revision, Slots: 8, Targets: map[string]MonitorTarget{}}
	for i, key := range []string{"a", "b", "c", "d", "e"} {
		id := int64(i + 1)
		b.Targets[key] = MonitorTarget{Plan: p, Available: true, Target: Target{Point: Point{Account: id, Group: 8, Model: p.Model, Protocol: p.Protocol}}, Members: []MonitorMember{{ID: id}}}
	}
	u, err := s.syncMonitors(b, 600)
	require.NoError(t, err)
	require.Len(t, u.Jobs, 4)
	for i, j := range u.Jobs {
		require.Equal(t, 8*i, j.DelaySeconds)
	}
	job := u.Jobs[0]
	u, err = s.syncMonitors(b, 720)
	require.NoError(t, err)
	require.Empty(t, u.Jobs)
	require.Len(t, u.Traffic, 5)
	batch := TrafficBatch{Revision: c.Revision, Readings: []TrafficReading{{TrafficRequest: TrafficRequest{Source: job.Source, From: 600, Through: 720, Step: 60}, Rounds: []MonitorCache{{}, {Samples: 1, Rate: 30}}}}}
	for range 2 {
		_, err = s.recordTraffic(batch, 720)
		require.NoError(t, err)
	}
	_, err = s.completeMonitor(MonitorResult{Source: job.Source, Result: Result{ID: job.ID, Candy: "unknown"}}, 721)
	require.NoError(t, err)
	rows, err := s.monitorView()
	require.NoError(t, err)
	require.Equal(t, []float64{30}, rows[0].CacheWindow.Values)
	require.Equal(t, int64(720), rows[0].TrafficThrough)
	u, err = s.syncMonitors(b, 780)
	require.NoError(t, err)
	for _, req := range u.Traffic {
		if req.Source == job.Source {
			require.Equal(t, int64(720), req.From)
		}
	}
}

func TestGroupMonitorOAuthFirstEdit(t *testing.T) {
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "quality.db"), "", "")
	require.NoError(t, err)
	defer s.Close()
	p := monitorTestPlan()
	c, err := s.saveMonitor(MonitorEdit{Group: p.Group, Plan: &p})
	require.NoError(t, err)
	target := MonitorTarget{Plan: p, Target: Target{Point: Point{Group: p.Group, Account: 2, Model: p.Model, Protocol: p.Protocol}}, Members: []MonitorMember{{ID: 2, Available: true}}, Available: true}
	batch := MonitorBatch{Revision: c.Revision, Slots: 1, Targets: map[string]MonitorTarget{"a": target}}
	u, err := s.syncMonitors(batch, 1000)
	require.NoError(t, err)
	require.Len(t, u.Jobs, 1)
	next := p
	next.OAuthFirst = true
	c, err = s.saveMonitor(MonitorEdit{Group: p.Group, Before: &p, Plan: &next})
	require.NoError(t, err)
	rows, err := s.monitorView()
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.True(t, rows[0].Running)
	u, err = s.completeMonitor(MonitorResult{Source: "a", Result: fullMonitorPass(u.Jobs[0].ID)}, 1010)
	require.NoError(t, err)
	require.True(t, u.OAuthFirst[p.Group])
	u, err = s.recordTraffic(TrafficBatch{Revision: c.Revision}, 1020)
	require.NoError(t, err)
	require.True(t, u.OAuthFirst[p.Group])
	_, err = s.saveMonitor(MonitorEdit{Group: p.Group, Before: &next, Plan: &p})
	require.NoError(t, err)
	rows, err = s.monitorView()
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.False(t, rows[0].Plan.OAuthFirst)
	require.NotNil(t, rows[0].Last)
	require.True(t, MonitorPassed(*rows[0].Last))
	require.Equal(t, int64(1610), rows[0].Next)
}

func TestMonitorGroupSaveIsolation(t *testing.T) {
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "q.db"), "", "")
	require.NoError(t, err)
	defer s.Close()
	a := monitorTestPlan()
	b := a
	b.Group = 9
	for _, p := range []MonitorPlan{a, b} {
		_, err = s.saveMonitor(MonitorEdit{Group: p.Group, Plan: &p})
		require.NoError(t, err)
	}
	next := a
	next.Minutes = 7
	next.Errors.Enabled = true
	next.Errors.Steps[1].Samples = 23
	c, err := s.saveMonitor(MonitorEdit{Group: 8, Before: &a, Plan: &next})
	require.NoError(t, err)
	require.Equal(t, []MonitorPlan{next, b}, c.Monitors)
	_, err = s.saveMonitor(MonitorEdit{Group: 8, Before: &a})
	require.Error(t, err)
	c, err = s.saveMonitor(MonitorEdit{Group: 9, Before: &b})
	require.NoError(t, err)
	require.Equal(t, []MonitorPlan{next}, c.Monitors)
}

func TestMonitorLastSourceCandyAndAvailability(t *testing.T) {
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "q.db"), "", "")
	require.NoError(t, err)
	defer s.Close()
	p := monitorTestPlan()
	c, err := s.saveMonitor(MonitorEdit{Group: p.Group, Plan: &p})
	require.NoError(t, err)
	a := MonitorTarget{Plan: p, Available: true, Target: Target{Point: Point{Account: 1, Group: 8, Model: p.Model, Protocol: p.Protocol}}, Members: []MonitorMember{{ID: 1}, {ID: 2}}}
	other := a
	other.Account = 3
	other.Members = []MonitorMember{{ID: 3}}
	other.Available = false
	b := MonitorBatch{Revision: c.Revision, Slots: 1, Targets: map[string]MonitorTarget{"a": a, "b": other}}
	u, err := s.syncMonitors(b, 600)
	require.NoError(t, err)
	require.Len(t, u.Jobs, 1)
	bad := MonitorResult{Source: "a", Partial: true, Result: Result{ID: u.Jobs[0].ID, Candy: "wrong"}}
	u, err = s.completeMonitor(bad, 605)
	require.NoError(t, err)
	require.Empty(t, u.Actions)
	rows, err := s.monitorView()
	require.NoError(t, err)
	require.True(t, rows[0].Warning)
	require.False(t, rows[0].Paused)
	bad.Partial = false
	_, err = s.completeMonitor(bad, 610)
	require.NoError(t, err)
	other.Available = true
	b.Targets["b"] = other
	u, err = s.syncMonitors(b, 630)
	require.NoError(t, err)
	require.Equal(t, map[int64]string{1: MonitorStop, 2: MonitorStop}, u.Actions[8])
	delete(b.Targets, "b")
	u, err = s.syncMonitors(b, 905)
	require.NoError(t, err)
	require.Empty(t, u.Actions)
	require.Len(t, u.Jobs, 1)
	require.True(t, u.Jobs[0].Recovery)
	_, err = s.completeMonitor(MonitorResult{Source: "a", Result: fullMonitorPass(u.Jobs[0].ID)}, 910)
	require.NoError(t, err)
	rows, err = s.monitorView()
	require.NoError(t, err)
	require.False(t, rows[0].Warning)
	require.False(t, rows[0].Paused)
}

func TestGroupMonitorLossSchedule(t *testing.T) {
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "q.db"), "", "")
	require.NoError(t, err)
	defer s.Close()
	p := monitorTestPlan()
	batch := MonitorBatch{Slots: 1, Targets: map[string]MonitorTarget{}}
	save := func(before *MonitorPlan) {
		c, err := s.saveMonitor(MonitorEdit{Group: p.Group, Before: before, Plan: &p})
		require.NoError(t, err)
		batch.Revision = c.Revision
		for i, k := range []string{"a", "b"} {
			id := int64(i + 1)
			batch.Targets[k] = MonitorTarget{Plan: p, Target: Target{Point: Point{Group: p.Group, Account: id}}, Members: []MonitorMember{{ID: id}}}
		}
	}
	syncAt := func(now int64) MonitorUpdate {
		u, err := s.syncMonitors(batch, now)
		require.NoError(t, err)
		require.Empty(t, u.Actions)
		return u
	}
	save(nil)
	old := syncAt(590)
	require.Empty(t, old.Losses)
	require.Len(t, old.Jobs, 1)
	batch.Slots = 0 // No probe capacity remains. The group must still get its loss check.
	batch.CheckLosses = true
	first := syncAt(600)
	require.Len(t, first.Losses, 1)
	require.Empty(t, syncAt(601).Losses)
	report := LossReport{LossRequest: first.Losses[0], Accounts: []AccountLoss{{Account: 2, Cost: 2, Revenue: 1, Difference: 1}}}
	s.recordLosses([]LossReport{report})
	require.Equal(t, &report, s.lossReports()[8])
	require.Empty(t, syncAt(899).Losses)
	refresh := syncAt(900)
	require.Len(t, refresh.Losses, 1)
	require.Equal(t, &report, s.lossReports()[8])
	s.recordLosses([]LossReport{{LossRequest: refresh.Losses[0], Failed: true}, report})
	require.True(t, s.lossReports()[8].Failed)
	require.Empty(t, syncAt(930).Losses)
	require.Len(t, syncAt(960).Losses, 1)
	before := p
	p.Loss.Minutes = 10
	save(&before)
	require.Empty(t, s.lossReports())
	changed := syncAt(970)
	require.Equal(t, []LossRequest{{Group: 8, Through: 970, Policy: p.Loss}}, changed.Losses)
	require.Equal(t, []string{old.Jobs[0].ID}, changed.Running)
	s.recordLosses([]LossReport{report})
	require.Empty(t, s.lossReports())
	before = p
	p.Loss.Interval = 0
	save(&before)
	require.Empty(t, syncAt(980).Losses)
	require.Empty(t, s.losses)
}

func TestMonitorCacheTrial(t *testing.T) {
	for _, tc := range []struct {
		name string
		hits int64
		want string
	}{
		{"zero hits", 0, MonitorStop}, {"below stricter stop", 159, MonitorStop}, {"equal to stop", 160, MonitorLow}, {"below normal", 279, MonitorLow}, {"equal to normal", 280, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "trial.db")
			s, err := Open(t.Context(), path, "", "")
			require.NoError(t, err)
			defer func() { _ = s.Close() }()
			p := monitorTestPlan()
			p.CacheStop = 30
			p.TimedCache = TimedCachePolicy{Minutes: 1, MinSamples: 3, Low: 60, Stop: 40}
			cfg, err := s.saveMonitor(MonitorEdit{Group: 8, Plan: &p})
			require.NoError(t, err)
			b := MonitorBatch{IndependentTraffic: true, Revision: cfg.Revision, Targets: map[string]MonitorTarget{}, Slots: 1}
			for i, key := range []string{"a", "b"} {
				id := int64(i + 1)
				b.Targets[key] = MonitorTarget{Plan: p, Available: true, Target: Target{Point: Point{Group: 8, Account: id}}, Members: []MonitorMember{{ID: id}}}
			}
			syncAt := func(now int64) MonitorUpdate { u, e := s.syncMonitors(b, now); require.NoError(t, e); return u }
			row := func() MonitorRow { rows, e := s.monitorView(); require.NoError(t, e); return rows[0] }
			job := syncAt(600).Jobs[0]
			_, err = s.completeMonitor(MonitorResult{Source: "a", Result: Result{ID: job.ID, Candy: "wrong"}}, 605)
			require.NoError(t, err)
			job = syncAt(905).Jobs[0]
			require.True(t, job.Recovery)
			u, err := s.completeMonitor(MonitorResult{Source: "a", Result: fullMonitorPass(job.ID)}, 917)
			require.NoError(t, err)
			require.Equal(t, MonitorTrial, u.Actions[8][1])
			b.Slots = 0
			request := func(now int64) TrafficRequest {
				for _, req := range syncAt(now).Traffic {
					if req.Source == "a" {
						return req
					}
				}
				t.Fatal("missing trial request")
				return TrafficRequest{}
			}
			record := func(req TrafficRequest, n int, tokens, hits int64) MonitorUpdate {
				r := TrafficReading{TrafficRequest: req, Window: &MonitorCache{Samples: n}, WindowTokens: tokens, WindowHits: hits}
				u, e := s.recordTraffic(TrafficBatch{Revision: cfg.Revision, Readings: []TrafficReading{r}}, req.WindowThrough+1)
				require.NoError(t, e)
				return u
			}
			first := request(960)
			require.Equal(t, int64(917), first.WindowFrom)
			require.Equal(t, MonitorTrial, record(first, 1, 100, 0).Actions[8][1])
			record(first, 3, 100, 100)
			require.Equal(t, 1, row().Trial.Samples)
			require.NoError(t, s.Close())
			s, err = Open(t.Context(), path, "", "")
			require.NoError(t, err)
			second := request(1200)
			require.Equal(t, int64(960), second.WindowFrom)
			record(second, 0, 0, 0)
			require.Equal(t, 1, row().Trial.Samples)
			last := request(1260)
			require.Equal(t, int64(1200), last.WindowFrom)
			u = record(last, 2, 300, tc.hits)
			require.Equal(t, tc.want, u.Actions[8][1])
			require.Nil(t, row().Trial)
			require.Empty(t, row().CacheWindow.Values)
			switch tc.want {
			case MonitorStop:
				require.Equal(t, int64(1561), row().Next)
				require.Contains(t, row().Reason, "试运行")
			case MonitorLow:
				require.True(t, row().RetryTrial)
				require.Equal(t, MonitorTrial, syncAt(row().RestoreAt).Actions[8][1])
				require.Zero(t, row().Trial.Samples)
			default:
				require.Contains(t, row().Note, "70.00%")
			}
		})
	}
}

func TestMonitorCacheTrialDisabledAndLastSource(t *testing.T) {
	p := monitorTestPlan()
	p.CacheMin = 0
	m := MonitorRow{MonitorTarget: MonitorTarget{Plan: p}, Paused: true}
	m.finish(MonitorResult{Result: fullMonitorPass("a")}, 1000)
	require.False(t, m.Paused)
	require.Nil(t, m.Trial)
	p.TimedCache.Stop = 40
	states := monitorStore{}
	for i, key := range []string{"a", "b"} {
		id := int64(i + 1)
		r := MonitorRow{MonitorTarget: MonitorTarget{Plan: p, Available: true, Target: Target{Point: Point{Group: 8, Account: id}}, Members: []MonitorMember{{ID: id}}}, Paused: true}
		r.finish(MonitorResult{Result: fullMonitorPass(key)}, 1000)
		states[key] = &monitorState{Row: r}
	}
	states.protectLastSource(nil)
	require.Equal(t, map[int64]string{2: MonitorTrial}, states.update().Actions[8])
	states["b"].Row.observe(1100, "passed")
	states.protectLastSource(nil)
	require.Equal(t, map[int64]string{1: MonitorTrial}, states.update().Actions[8])
	states["a"].Row.finish(MonitorResult{Result: Result{ID: "next", Candy: "wrong"}}, 1110)
	require.Nil(t, states["a"].Row.Trial)
	require.Equal(t, MonitorStop, states.update().Actions[8][1])
}

func TestMonitorHistoryPrioritizesWithoutGrantingRecovery(t *testing.T) {
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "history.db"), "", "")
	require.NoError(t, err)
	defer s.Close()
	p := monitorTestPlan()
	cfg, err := s.saveMonitor(MonitorEdit{Group: p.Group, Plan: &p})
	require.NoError(t, err)
	b := MonitorBatch{Revision: cfg.Revision, Targets: map[string]MonitorTarget{}, Slots: 2, SameSource: true}
	for i, src := range []string{"weak", "strong"} {
		id := int64(i + 1)
		b.Targets[src] = MonitorTarget{Target: Target{Point: Point{Account: id, Group: p.Group}}, Members: []MonitorMember{{ID: id, Available: true}}, Available: true, Plan: p, History: CacheHistory{Through: 600, Rate: []float64{75, 97}[i], Samples: 1000}}
	}
	syncAt := func(at int64) MonitorUpdate { u, e := s.syncMonitors(b, at); require.NoError(t, e); return u }
	for _, job := range syncAt(600).Jobs {
		_, err = s.completeMonitor(MonitorResult{Source: job.Source, Result: Result{ID: job.ID, Candy: "wrong"}}, 620)
		require.NoError(t, err)
	}
	require.Empty(t, syncAt(919).Jobs)
	u := syncAt(920)
	require.Equal(t, "strong", u.Jobs[0].Source)
	for _, j := range u.Jobs {
		u, err = s.completeMonitor(MonitorResult{Source: j.Source, Result: fullMonitorPass(j.ID)}, 940)
		require.NoError(t, err)
	}
	rows, err := s.monitorView()
	require.NoError(t, err)
	require.True(t, rows[1].Trial.Unrestricted)
	require.Zero(t, rows[1].Trial.Samples)
	require.Equal(t, MonitorTrial, u.Actions[p.Group][1])
	require.Empty(t, u.Actions[p.Group][2])
	ordinary := b.Targets["weak"]
	ordinary.Account = 3
	ordinary.Members = []MonitorMember{{ID: 3, Available: true}}
	b.Targets["normal"] = ordinary
	u = syncAt(970)
	require.Len(t, u.Trials[p.Group], 2)
	require.Greater(t, u.Trials[p.Group][1].Weight, u.Trials[p.Group][0].Weight)
	require.Equal(t, MonitorTrial, u.Actions[p.Group][2])
	delete(b.Targets, "strong")
	require.Empty(t, syncAt(980).Actions[p.Group][2])
}

func TestMonitorRecountsLegacyTrialAndIgnoresLateBridge(t *testing.T) {
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "upgrade.db"), "", "")
	require.NoError(t, err)
	defer s.Close()
	p := monitorTestPlan()
	cfg, err := s.saveMonitor(MonitorEdit{Group: 8, Plan: &p})
	require.NoError(t, err)
	target := MonitorTarget{Target: Target{Point: Point{Account: 1, Group: 8}}, Members: []MonitorMember{{ID: 1, Available: true}}, Available: true, Plan: p}
	old := monitorStore{"a": {Row: MonitorRow{MonitorTarget: target, ObserveSince: 600, Trial: &CacheTrial{Through: 840, Samples: 15}, CacheWindow: MonitorWindow{Values: []float64{10}}}}}
	require.NoError(t, put(s.db, "monitor", "current", 840, old))
	batch := MonitorBatch{Revision: cfg.Revision, SameSource: true, IndependentTraffic: true, Targets: map[string]MonitorTarget{"a": target}}
	u, err := s.syncMonitors(batch, 900)
	require.NoError(t, err)
	require.Len(t, u.Traffic, 1)
	require.Equal(t, int64(600), u.Traffic[0].WindowFrom)
	data := TrafficBatch{Revision: cfg.Revision, Readings: []TrafficReading{{TrafficRequest: u.Traffic[0], Window: &MonitorCache{Samples: 2}, WindowTokens: 100, WindowHits: 10}}}
	_, err = s.recordTraffic(data, 901)
	require.NoError(t, err)
	data.SameSource = true
	data.Readings[0].WindowHits = 95
	data.Readings[0].Switched = 1
	_, err = s.recordTraffic(data, 902)
	require.NoError(t, err)
	_, err = s.syncMonitors(batch, 903)
	require.NoError(t, err)
	rows, err := s.monitorView()
	require.NoError(t, err)
	require.Empty(t, rows[0].CacheWindow.Values)
	require.Equal(t, 2, rows[0].Trial.Samples)
	require.Equal(t, 1, rows[0].Trial.Switched)
	require.Equal(t, 95., rows[0].Trial.Rate)
}

func TestMonitorStopClearsOnlyOwnedState(t *testing.T) {
	for _, mode := range []string{"disable", "remove", "config", "upgrade"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "quality.db")
			s, err := Open(t.Context(), path, "", "")
			require.NoError(t, err)
			defer func() { _ = s.Close() }()
			p := monitorTestPlan()
			p.Errors.Enabled = true
			other := p
			other.Group = 9
			c := s.cfg
			c.Monitors = []MonitorPlan{p, other}
			require.NoError(t, s.save(c))
			revision := s.cfg.Revision
			makeTarget := func(plan MonitorPlan, id int64) MonitorTarget {
				return MonitorTarget{Plan: plan, Target: Target{Point: Point{Group: plan.Group, Account: id, Model: plan.Model, Protocol: plan.Protocol}},
					Available: true, Members: []MonitorMember{{ID: id, Available: true}}}
			}
			rows := monitorStore{
				"stopped": {Lease: "old", Row: MonitorRow{MonitorTarget: makeTarget(p, 1), Paused: true, Running: true}},
				"low":     {Row: MonitorRow{MonitorTarget: makeTarget(p, 2), Demoted: true, RestoreAt: 2000, RetryTrial: true}},
				"trial":   {Row: MonitorRow{MonitorTarget: makeTarget(p, 3), Trial: &CacheTrial{Samples: 9}}},
				"warning": {Row: MonitorRow{MonitorTarget: makeTarget(p, 4), Paused: true, Warning: true}},
				"other":   {Lease: "keep", Until: 2000, Row: MonitorRow{MonitorTarget: makeTarget(other, 1), Demoted: true, RestoreAt: 2000, Running: true}},
			}
			require.NoError(t, put(s.db, "monitor", "current", 500, rows))
			losses := s.scheduleLosses(rows, 501)
			off := p
			off.Enabled = false
			switch mode {
			case "disable":
				_, err = s.saveMonitor(MonitorEdit{Group: p.Group, Before: &p, Plan: &off})
			case "remove":
				_, err = s.saveMonitor(MonitorEdit{Group: p.Group, Before: &p})
			case "config":
				c = s.cfg
				c.Monitors = []MonitorPlan{other}
				err = s.save(c)
			case "upgrade":
				c = s.cfg
				c.Monitors = []MonitorPlan{off, other}
				require.NoError(t, put(s.db, "config", "current", 502, c))
				require.NoError(t, s.Close())
				s, err = Open(t.Context(), path, "", "")
			}
			require.NoError(t, err)
			stored, err := s.monitorStore()
			require.NoError(t, err)
			require.Equal(t, monitorStore{"other": rows["other"]}, stored)
			state, err := s.monitorSnapshot()
			require.NoError(t, err)
			require.Equal(t, []int64{other.Group}, state.ErrorGroups)
			require.Empty(t, state.Trials)
			require.Equal(t, []string{"keep"}, state.Running)
			require.Equal(t, MonitorActions{other.Group: {1: MonitorLow}}, state.Actions)
			for _, r := range losses {
				s.recordLosses([]LossReport{{LossRequest: r}})
			}
			require.NotContains(t, s.losses, p.Group)
			if mode != "upgrade" {
				require.NotNil(t, s.lossReports()[other.Group])
			}
			late := MonitorResult{Source: "stopped", Result: Result{ID: "old", Candy: "wrong"}}
			u, err := s.completeMonitor(late, 505)
			require.NoError(t, err)
			require.Equal(t, state.MonitorUpdate, u)
			u, err = s.recordTraffic(TrafficBatch{Revision: revision}, 506)
			require.NoError(t, err)
			require.Equal(t, state.MonitorUpdate, u)
			var before *MonitorPlan
			if mode == "disable" || mode == "upgrade" {
				before = &off
			}
			c, err = s.saveMonitor(MonitorEdit{Group: p.Group, Before: before, Plan: &p})
			require.NoError(t, err)
			batch := MonitorBatch{Revision: c.Revision, Slots: 1, Targets: map[string]MonitorTarget{
				"stopped": makeTarget(p, 1), "other": makeTarget(other, 1),
			}}
			u, err = s.syncMonitors(batch, 510)
			require.NoError(t, err)
			require.Len(t, u.Jobs, 1)
			require.False(t, u.Jobs[0].Recovery)
			require.NotEqual(t, "old", u.Jobs[0].ID)
			u, err = s.completeMonitor(late, 512)
			require.NoError(t, err)
			require.Equal(t, state.Actions, u.Actions)
			require.Len(t, u.Running, 2)
		})
	}
}

func TestMonitorStopRollsBackWithFailedSave(t *testing.T) {
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "q.db"), "", "")
	require.NoError(t, err)
	defer s.Close()
	p := monitorTestPlan()
	cfg, err := s.saveMonitor(MonitorEdit{Group: p.Group, Plan: &p})
	require.NoError(t, err)
	rows := monitorStore{"a": {Row: MonitorRow{MonitorTarget: MonitorTarget{Target: Target{Point: Point{Group: p.Group}}, Plan: p}, Paused: true}}}
	require.NoError(t, put(s.db, "monitor", "current", 100, rows))
	s.scheduleLosses(rows, 100)
	_, err = s.db.Exec("CREATE TRIGGER fail_config BEFORE INSERT ON items WHEN NEW.kind='config' BEGIN SELECT RAISE(ABORT,'save failed'); END")
	require.NoError(t, err)
	_, err = s.saveMonitor(MonitorEdit{Group: p.Group, Before: &p})
	require.ErrorContains(t, err, "save failed")
	require.Equal(t, cfg, s.cfg)
	require.Contains(t, s.losses, p.Group)
	stored, err := s.monitorStore()
	require.NoError(t, err)
	require.Equal(t, rows, stored)
}
