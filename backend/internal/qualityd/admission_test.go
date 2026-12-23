package qualityd

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func completeSample(j Job) Result {
	r := Result{Target: j.Target, ID: j.ID, Revision: j.Revision, At: time.Now().Unix(), Candy: "pass", Dubias: &DubiasResult{Used: 3, ExpectedRank: 1, Status: "匹配"}, Calls: j.Plan.Rounds + 4, ReuseSamples: j.Plan.Rounds - 1, Data: map[string]float64{}}
	for i := 0; i < j.Plan.Rounds; i++ {
		r.Turns = append(r.Turns, Turn{First: 100, Duration: 2000, Rate: 90, Input: 100, Read: 99, TextTokens: 100, Output: 100})
	}
	for k, b := range Defaults().Schemes[0].Bounds {
		r.Data[k] = b[0]
	}
	return r
}

func TestAdmissionThroughPromotion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "q.db")
	s, err := Open(context.Background(), path, "token", "")
	require.NoError(t, err)
	p := DefaultPlan()
	p.Group, p.Enabled, p.Model, p.Route, p.Rounds, p.Hold, p.TrialPasses = 9, true, "m", true, 1, 0, 2
	p.Accounts = []int64{7}
	c := Defaults()
	c.Plans = []Plan{p}
	require.NoError(t, s.save(c))
	req := Admission{Revision: 1, Target: Target{Name: "candidate", Point: Point{Group: 9, Model: "m", Protocol: "responses"}}}
	j, err := s.startAdmission(req)
	require.NoError(t, err)
	require.Equal(t, "score", j.Plan.Candy)
	require.Equal(t, 3, j.Plan.Rounds)
	require.Positive(t, j.Plan.Hold)
	r := completeSample(j)
	ok, err := s.checkAdmission(r)
	require.NoError(t, err)
	require.True(t, ok)
	_, err = s.checkAdmission(r)
	require.Error(t, err)
	require.NoError(t, s.Close())
	s, err = Open(context.Background(), path, "token", "")
	require.NoError(t, err)
	defer s.Close()
	a := Enrollment{ID: r.ID, Account: 8}
	require.NoError(t, s.enrolled(a))
	require.NoError(t, s.enrolled(a))
	require.Equal(t, []int64{7, 8}, s.cfg.Plans[0].Accounts)
	req.Account = 8
	get := func() Row { var row Row; require.NoError(t, fetch(s.db, "row", req.IDKey(), &row)); return row }
	require.NotNil(t, get().Trial)
	batch := Batch{Revision: s.cfg.Revision, Targets: []Target{req.Target}, Slots: 1}
	u, err := s.syncBatch(batch)
	require.NoError(t, err)
	require.Empty(t, u.Jobs)
	for i, expected := range []int{1, 0, 1, 2} {
		row := get()
		row.Next = 0
		require.NoError(t, put(s.db, "row", req.IDKey(), r.At, row))
		u, err = s.syncBatch(batch)
		require.NoError(t, err)
		require.Len(t, u.Jobs, 1)
		sample := completeSample(u.Jobs[0])
		if i == 1 {
			sample.Candy = "wrong"
			sample.Data["candy"] = 0
		}
		_, err = s.finish(sample)
		require.NoError(t, err)
		row = get()
		if expected < 2 {
			require.NotNil(t, row.Trial)
			require.Equal(t, expected, row.Trial.Passes)
			require.Equal(t, sample.At+300, row.Next)
		} else {
			require.Nil(t, row.Trial)
			require.Equal(t, sample.At+1800, row.Next)
		}
	}
	var v spend
	require.NoError(t, fetch(s.db, "spend", Day(r.At)+"/"+p.Key(), &v))
	require.Equal(t, 35, v.Calls)
}

func TestAdmissionRequiresEveryMetricAndCurrentPlan(t *testing.T) {
	s, err := Open(context.Background(), ":memory:", "token", "")
	require.NoError(t, err)
	defer s.Close()
	p := DefaultPlan()
	p.Group, p.Enabled, p.Model, p.DailyLimit = 2, true, "m", 7
	s.cfg.Plans = []Plan{p}
	req := Admission{Target: Target{Point: Point{Group: 2, Protocol: "responses", Model: "m"}}}
	j, err := s.startAdmission(req)
	require.NoError(t, err)
	_, err = s.startAdmission(req)
	require.ErrorContains(t, err, "调用次数")
	for _, key := range requiredChecks {
		r := completeSample(j)
		delete(r.Data, key)
		r.Grade = s.cfg.Schemes[0].Grade(j.Plan, r.Data)
		require.Contains(t, r.failedCheck(j.Plan), "缺少数据", key)
	}
	r := completeSample(j)
	r.Grade = s.cfg.Schemes[0].Grade(j.Plan, r.Data)
	r.Data["dubias"] = 0
	require.Contains(t, r.failedCheck(j.Plan), "指纹")
	s.cfg.Plans[0].Enabled = false
	ok, err := s.checkAdmission(completeSample(j))
	require.NoError(t, err)
	require.False(t, ok)
	var stored Result
	require.NoError(t, fetch(s.db, "result", j.ID, &stored))
	require.Equal(t, "rejected", stored.Admission)
	require.Contains(t, stored.AdmissionNote, "变更")
}

func TestQualitySwitchAndObserveOnly(t *testing.T) {
	s, err := Open(context.Background(), ":memory:", "token", "")
	require.NoError(t, err)
	defer s.Close()
	p := DefaultPlan()
	p.Group, p.Enabled, p.Route, p.Model, p.ExcludeLow = 2, true, true, "m", true
	s.cfg.Plans = []Plan{p}
	pt := Point{Group: 2, Account: 9, Protocol: "responses", Model: "m"}
	start := time.Now().Unix()/30*30 - 300
	b := Batch{Targets: []Target{{Point: pt}}, Collected: start, Slots: 1, ObserveOnly: []Point{pt}}
	u, err := s.syncBatch(b)
	require.NoError(t, err)
	require.Empty(t, u.Jobs)
	b.Collected += 300
	b.Live = []Live{{Point: pt, Bucket: start, Failures: 21}}
	u, err = s.syncBatch(b)
	require.NoError(t, err)
	require.Len(t, u.Ranks, 1)
	require.Zero(t, u.Ranks[0].Score)
	require.False(t, u.Ranks[0].Excluded)
	c := s.cfg
	c.PauseRouting = true
	require.NoError(t, s.save(c))
	b.Revision++
	u, err = s.syncBatch(b)
	require.NoError(t, err)
	require.Empty(t, u.Ranks)
	var row Row
	require.NoError(t, fetch(s.db, "row", pt.IDKey(), &row))
	require.True(t, row.Known)
	require.True(t, row.PassiveOnly)
	require.False(t, row.Routed)
	b.Targets = nil
	u, err = s.syncBatch(b)
	require.NoError(t, err)
	require.Empty(t, u.Ranks)
	require.NoError(t, fetch(s.db, "row", pt.IDKey(), &row))
	require.True(t, row.Inactive)
}

func TestTrialUsesFullChecksAndConfirmedTrafficFaults(t *testing.T) {
	p := DefaultPlan().fullCheck()
	p.TrialPasses = 3
	sample := completeSample(Job{Plan: p})
	sample.Grade = Defaults().Schemes[0].Grade(p, sample.Data)
	row := Row{Trial: &Trial{}, RealKnown: true, RealScore: 30, Evidence: Evidence{SameModel: 6}}
	row.advanceTrial(p, sample)
	require.Equal(t, 1, row.Trial.Passes)
	row.Evidence.Alert = true
	row.advanceTrial(p, sample)
	require.Zero(t, row.Trial.Passes)
	row.Evidence.Alert = false
	row.Evidence.Fault = true
	row.advanceTrial(p, sample)
	require.Zero(t, row.Trial.Passes)
	row.Evidence.Fault = false
	row.Excluded = true // A previous probe must not count against the next clean run.
	row.advanceTrial(p, sample)
	require.Equal(t, 1, row.Trial.Passes)
	delete(sample.Data, "dubias")
	row.advanceTrial(p, sample)
	require.Zero(t, row.Trial.Passes)
	require.Contains(t, row.Trial.Note, "缺少数据")
}
