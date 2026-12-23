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
	return MonitorPlan{Group: 8, Enabled: true, Model: "m", Protocol: "responses", Minutes: 10, CacheMin: 70}
}
func TestGroupMonitorSettings(t *testing.T) {
	c := Defaults()
	p := monitorTestPlan()
	c.Monitors = []MonitorPlan{p}
	require.NoError(t, c.Validate())
	c.Monitors = append(c.Monitors, p)
	require.Error(t, c.Validate())
	for _, edit := range []func(*MonitorPlan){func(v *MonitorPlan) { v.Minutes = 0 }, func(v *MonitorPlan) { v.CacheMin = 101 }, func(v *MonitorPlan) { v.Model = "*" }, func(v *MonitorPlan) { v.Protocol = "bad" }} {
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
	v.Result.ID = u.Jobs[0].ID
	v.Result.Data = map[string]float64{"dubias": 100}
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
	require.Zero(t, m.LowSince)
	apply(2200, low)
	apply(2800, nil)
	require.False(t, m.Demoted)
	require.Zero(t, m.LowSince)
	apply(3400, low)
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
	require.False(t, m.Paused)
	require.True(t, m.Demoted)
	apply(6400, &MonitorCache{Rate: 70, Peak: 70, Samples: 2})
	require.False(t, m.Demoted)
	apply(7000, &MonitorCache{Rate: 66, Peak: 69, Samples: 24, Minutes: 10})
	require.True(t, m.Demoted)
}
func TestGroupMonitorProbeOrder(t *testing.T) {
	for _, tc := range []struct {
		name            string
		wrong, recovery bool
		calls           int
	}{{"normal", false, false, 5}, {"fail", true, false, 4}, {"recovery", false, true, 4}} {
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
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"` + answer + `"}}]}`))}, nil
			})
			in := Input{URL: "https://example.invalid", Key: "test", Prompt: "candy?", Answer: "1", Job: Job{Plan: Plan{Protocol: "chat", Model: "m", Tokens: 2048, Rounds: 1}}}
			r := MonitorProbe(context.Background(), in, tc.recovery, func(v Result) { early = calls; require.Equal(t, "wrong", v.Candy) })
			require.Equal(t, tc.calls, calls)
			require.Equal(t, tc.calls, r.Calls)
			require.Equal(t, 100., r.Data["dubias"])
			require.Len(t, r.Turns, tc.calls-4)
			if tc.wrong {
				require.Equal(t, 1, early)
			} else {
				require.Zero(t, early)
			}
		})
	}
}
