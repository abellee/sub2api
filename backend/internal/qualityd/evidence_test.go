package qualityd

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTrafficWindowsAndConfidence(t *testing.T) {
	const end = 100000
	h := history{}
	for _, v := range []Live{
		{Bucket: end - 300, N: 4, Failures: 1, Client: 50, Platform: 50, Unknown: 55, Cold: Timing{4, 4000, 7000}},
		{Bucket: end - 900, Source: 1, N: 5, Warm: Timing{5, 2000, 3000}, Input: 8000, Read: 4000, Followups: 3, Classified: true},
		{Bucket: end - 3600, Source: 2, N: 4, SpeedN: 4, Speed: 35},
		{Bucket: end - 86400, Source: 1, N: 10},
		{Bucket: end - 600, Source: 3, N: 200, Speed: 900, SpeedN: 200, Input: 200000, Read: 200000, Classified: true, Cold: Timing{200, 1, 1}},
		{Bucket: end - 86700, N: 500},
	} {
		h.add(v, end)
	}
	e := h.summarize(end)
	require.Equal(t, [4]int{5, 210, 214, 224}, e.Windows)
	require.Equal(t, [4]int{5, 15, 4, 200}, e.Sources)
	require.Equal(t, 1440, e.Minutes)
	require.InDelta(t, 11.45, e.SameModel, .001)
	require.InDelta(t, 9.5, e.Recent, .001)
	require.Equal(t, 3000., e.Metrics["first"])
	require.Equal(t, 50., e.Metrics["cache"])
	require.Equal(t, 35., e.Metrics["speed"])
	require.False(t, e.Alert) // One failure in five is not enough to flag the account.
	require.Less(t, e.Effective, 15.)
	require.Equal(t, 4, h.exact.Real.N)
	h.add(Live{Bucket: end - 300, N: 20}, end)
	e = h.summarize(end)
	require.Equal(t, 30, e.Minutes)
	require.Equal(t, 0, e.Sources[2])
	require.Equal(t, 1., e.Confidence)
	var cold history
	cold.add(Live{Bucket: end - 300, N: 50, Input: 900, Read: 0, First: 10000}, end)
	require.NotContains(t, cold.summarize(end).Metrics, "cache")
	require.NotContains(t, cold.summarize(end).Metrics, "first")
}

func TestScoringWindowUsesOnlySamplesInsideSelectedWindow(t *testing.T) {
	const end = 100000
	h := history{}
	h.add(Live{Bucket: end - 300, N: 10}, end, 5)
	h.add(Live{Bucket: end - 600, Failures: 10}, end, 5)
	short := h.summarize(end, 5)
	require.Equal(t, 100., short.Metrics["success"])
	long := h.summarize(end, 30)
	require.Less(t, long.Metrics["success"], 100.)
}
func TestTrafficMixAndPressure(t *testing.T) {
	p := DefaultPlan()
	p.Model = "test"
	s := Defaults().Schemes[0]
	s.Weights = map[string]float64{"success": 100}
	r := Row{Load: &Load{Capacity: 10}, Evidence: Evidence{AsOf: 300, Confidence: 1, SameModel: 30, Recent: 20, Metrics: map[string]float64{"success": 100}}}
	a := &Result{Data: map[string]float64{"success": 70}}
	mixGrades(&r, p, s, a)
	require.Equal(t, 70., r.Score)
	require.Equal(t, [3]float64{60, 30, 10}, r.Shares)
	r.Load.Current = 9
	mixGrades(&r, p, s, a)
	require.Less(t, r.Score, 70.)
	require.True(t, r.Load.busy())
	p.Mix = &Mix{Real: 20, Active: 80}
	mixGrades(&r, p, s, a)
	require.Equal(t, 20., r.Score)
	p.Mix = &Mix{Real: 20, Active: 70}
	require.Error(t, p.Validate())
	p.Mix = defaultMix()
	high := Result{Grade: Grade{Known: true, Score: 95}}
	interval, _ := Advance(p, r, high)
	require.Equal(t, 2*p.Min, interval)
	r.Interval = interval
	r.Evidence.Alert = true
	interval, _ = Advance(p, r, high)
	require.Equal(t, p.Min, interval)
	r.Evidence.Alert = false
	r.Evidence.Recent = 0
	interval, _ = Advance(p, r, high)
	require.Equal(t, p.Min, interval)
	v := Live{}
	v.CountAttempt("provider", "upstream", "upstream_stream_truncated", 502, false, true)
	v.CountAttempt("provider", "upstream", "upstream_stream_truncated", 502, false, false)
	v.CountAttempt("provider", "upstream", "rate_limit_exceeded", 429, false, false)
	require.Equal(t, 1, v.Client)
	require.Equal(t, 1, v.Limited)
	require.Equal(t, 1, v.Interrupted)
	require.Equal(t, 2, v.Failures)
}
func TestPassiveSwitchAndReconciliation(t *testing.T) {
	s, err := Open(context.Background(), ":memory:", "test", "")
	require.NoError(t, err)
	defer s.Close()
	c := Defaults()
	p := DefaultPlan()
	p.Mix = nil
	p.Model = "test"
	p.Group = 94
	p.Enabled = true
	p.Candy = "exclude"
	c.Plans = []Plan{p}
	require.NoError(t, s.save(c))
	require.Equal(t, defaultMix(), s.cfg.Plans[0].Mix)
	point := Point{94, 148, "test", "responses"}
	now := time.Now().Unix()
	end := now / 300 * 300
	b := Batch{Revision: 1, Collected: end, Slots: 4, Targets: []Target{{point, "unit"}}, Loads: map[int64]Load{148: {Capacity: 5, Waiting: 1}}, References: []Live{{Point: point, Source: 1, Bucket: end - 270, N: 12, Cold: Timing{12, 5000, 9000}}}}
	seed := func() {
		_, err := s.syncBatch(Batch{Revision: b.Revision, Collected: end - 270, Targets: b.Targets})
		require.NoError(t, err)
	}
	seed()
	get := func() Row { var r Row; require.NoError(t, fetch(s.db, "row", point.IDKey(), &r)); return r }
	u, err := s.syncBatch(b)
	require.NoError(t, err)
	require.Empty(t, u.Jobs)
	require.Contains(t, get().Notice, "负载")
	row := get()
	row.Last = &Result{At: now, Candy: "wrong", Data: map[string]float64{"candy": 0}}
	require.NoError(t, put(s.db, "row", point.IDKey(), now, row))
	c = s.cfg
	c.Plans = []Plan{p}
	c.Plans[0].PassiveOnly = true
	require.NoError(t, s.save(c))
	b.Revision = 2
	b.Live = []Live{{Point: point, Bucket: end - 270, N: 8, DurationN: 8, Duration: 1200}}
	seed()
	for range 2 {
		u, err = s.syncBatch(b)
		require.NoError(t, err)
		require.Empty(t, u.Jobs)
		require.Empty(t, u.Ranks)
	}
	row = get()
	require.True(t, row.Known)
	require.Equal(t, row.RealScore, row.Score)
	require.False(t, row.Excluded)
	require.False(t, row.ActiveKnown)
	require.Nil(t, row.Last)
	require.Zero(t, row.Next)
	require.Zero(t, row.Evidence.Sources[1])
	require.Equal(t, 8, row.Real.N)
	require.Equal(t, 1200., row.Evidence.Metrics["duration"])
	require.Equal(t, [3]float64{100, 0, 0}, row.Shares)
	raw, _ := json.Marshal(point)
	_, err = s.dispatch(httptest.NewRequest("POST", Prefix+"retest", bytes.NewReader(raw)))
	require.ErrorContains(t, err, "关闭主动检测")
	spent, err := all[spend](s.db, "spend", -1)
	require.NoError(t, err)
	require.Empty(t, spent)
	b.Live = nil
	_, err = s.syncBatch(b)
	require.NoError(t, err)
	require.False(t, get().Known)
	c = s.cfg
	c.Plans = []Plan{p}
	require.NoError(t, s.save(c))
	b.Revision = 3
	b.Loads = nil
	u, err = s.syncBatch(b)
	require.NoError(t, err)
	require.Len(t, u.Jobs, 1)
	c = s.cfg
	c.Plans = []Plan{p}
	c.Plans[0].PassiveOnly = true
	require.NoError(t, s.save(c))
	_, err = s.finish(Result{Target: b.Targets[0], ID: u.Jobs[0].ID, At: now, Calls: 1, Candy: "wrong", Data: map[string]float64{"candy": 0}})
	require.NoError(t, err)
	require.False(t, get().Excluded)
	require.Nil(t, get().Last)
	b.Revision = 4
	b.Targets = nil
	_, err = s.syncBatch(b)
	require.NoError(t, err)
	require.True(t, get().Inactive)
}

func TestPassiveReportUsesGroupOnly(t *testing.T) {
	s, err := Open(context.Background(), ":memory:", "test", "")
	require.NoError(t, err)
	defer s.Close()
	start := time.Date(2026, 12, 18, 0, 0, 0, 0, Zone)
	p := DefaultPlan()
	p.Enabled = true
	p.Group = 94
	p.Model = "test"
	p.PassiveOnly = true
	s.cfg.Plans = []Plan{p}
	v := Live{Point: Point{94, 148, "test", "responses"}, N: 8, Failures: 2, Client: 50, Bucket: start.Unix()}
	require.NoError(t, put(s.db, "live", "sample", v.Bucket, v))
	v.Source = 1
	v.N = 300
	require.NoError(t, put(s.db, "reference", "cross", v.Bucket, v))
	report, err := s.report(start)
	require.NoError(t, err)
	require.Equal(t, 8, report.Total.Real.N)
	require.Equal(t, 0, report.Total.Scored)
	require.Zero(t, report.Unlimited)
	require.True(t, report.Total.RealGrade.Known)
	require.Equal(t, 33.3, report.Total.RealGrade.Score)
}

func TestSparseTrafficAndConfirmedFailures(t *testing.T) {
	p := DefaultPlan()
	p.PassiveOnly = true
	s := Defaults().Schemes[0]
	for _, tc := range []struct {
		ok, fail              int
		provisional, excluded bool
	}{
		{20, 0, true, false}, {4, 1, true, false}, {0, 2, true, false}, {3, 2, false, true}, {0, 5, false, true},
	} {
		var h history
		h.add(Live{Bucket: 300, N: tc.ok, Failures: tc.fail}, 330, 5)
		r := Row{Evidence: h.summarize(330, 5)}
		mixGrades(&r, p, s, nil)
		require.True(t, r.Known)
		require.Equal(t, tc.provisional, r.Provisional)
		require.Equal(t, tc.excluded, r.Excluded)
		require.Equal(t, tc.excluded, r.Evidence.Alert)
		if tc.fail == 0 {
			require.Equal(t, 100., r.Score)
			require.Less(t, r.Reliability, .5)
			require.Equal(t, "observe", assess(r.Grade, r.Provisional, "").Action)
		}
	}
}

func TestPartialActiveDataCannotPromoteSparseTraffic(t *testing.T) {
	p := DefaultPlan()
	s := Defaults().Schemes[0]
	r := Row{Evidence: Evidence{SameModel: 1, Confidence: .05, Metrics: map[string]float64{"success": 100, "first": 100, "duration": 200, "tail": 200}}}
	mixGrades(&r, p, s, &Result{Data: map[string]float64{"success": 100}})
	require.True(t, r.Provisional)
	require.Equal(t, 100., r.Score)
	p.Mix = &Mix{Real: 100}
	r.Evidence = Evidence{}
	mixGrades(&r, p, s, &Result{Data: map[string]float64{"success": 100}})
	require.False(t, r.Known)
	require.Zero(t, r.Reliability)
	require.Zero(t, r.Coverage)
}
