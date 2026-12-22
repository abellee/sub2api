package qualityd

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAccountRecommendations(t *testing.T) {
	s, err := Open(context.Background(), ":memory:", "test", "")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	p := DefaultPlan()
	p.Group, p.Enabled, p.Model = 2, true, "test"
	other := p
	other.Protocol = "chat"
	s.cfg.Plans = []Plan{p, other}
	at := time.Now().Unix()
	point := Point{Group: 2, Model: p.Model, Protocol: p.Protocol}
	rows := []Row{
		{Grade: Grade{Known: true, Score: 91}},
		{Grade: Grade{Known: true, Score: 91}},
		{Grade: Grade{Known: true, Score: 83}},
		{Grade: Grade{Known: true, Score: 99}, Evidence: Evidence{Alert: true, Limited: 3}},
		{Grade: Grade{Known: true, Score: 69}},
		{Grade: Grade{Known: true, Score: 100}, Provisional: true},
		{Grade: Grade{Excluded: true, Reason: "candy"}},
		{Grade: Grade{Known: true, Score: 100}, Inactive: true},
		{Grade: Grade{Known: true, Score: 80}},
		{Grade: Grade{Known: true, Score: 100}},
	}
	for i, r := range rows {
		r.Point = point
		r.Account = int64(i + 1)
		r.WindowStart = at
		if i == 8 {
			r.Protocol = "chat"
		}
		if i == 9 {
			r.Account = 0
		}
		require.NoError(t, put(s.db, "row", r.IDKey(), at, r))
	}
	data, err := s.dispatch(httptest.NewRequest("GET", Prefix+"state", nil))
	require.NoError(t, err)
	want := map[int64]Recommendation{
		1: {Action: "use", Label: "优先使用", Priority: 1},
		2: {Action: "use", Label: "优先使用", Priority: 1},
		3: {Action: "use", Label: "继续使用", Priority: 3},
		4: {Action: "backup", Label: "仅作备用", Priority: 4},
		5: {Action: "backup", Label: "仅作备用", Priority: 5},
		6: {Action: "observe", Label: "继续观察"},
		7: {Action: "pause", Label: "建议暂停"},
		9: {Action: "use", Label: "继续使用", Priority: 1},
	}
	state, ok := data.(map[string]any)
	require.True(t, ok)
	actual, ok := state["Rows"].([]Row)
	require.True(t, ok)
	require.Len(t, actual, len(rows))
	for _, r := range actual {
		expected, ok := want[r.Account]
		if !ok {
			require.Nil(t, r.Recommendation)
			continue
		}
		require.NotNil(t, r.Recommendation)
		require.NotEmpty(t, r.Recommendation.Basis)
		expected.Basis = r.Recommendation.Basis
		require.Equal(t, expected, *r.Recommendation)
		require.Nil(t, r.Reference)
		require.False(t, r.Routed)
	}
}

func TestPassiveReportRecommendsCurrentAccountsOnly(t *testing.T) {
	s, err := Open(context.Background(), ":memory:", "test", "")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	p := DefaultPlan()
	p.Group, p.Enabled, p.Model, p.PassiveOnly = 2, true, "test", true
	s.cfg.Plans = []Plan{p}
	start := time.Date(2026, 12, 10, 0, 0, 0, 0, Zone)
	for i := int64(1); i <= 4; i++ {
		point := Point{Group: 2, Model: p.Model, Protocol: p.Protocol, Account: i}
		row := Row{Target: Target{Point: point}, Inactive: i == 4}
		require.NoError(t, put(s.db, "row", point.IDKey(), start.Unix(), row))
		v := Live{Point: point, N: 20, Classified: true, Cold: Timing{20, 500, 700}, Input: 1000, Read: 950, Speed: 90, SpeedN: 20, First: 500, Tail: 700, Duration: 2500, DurationN: 20}
		if i == 2 {
			v.Read = 650
		}
		if i == 3 {
			v.N = 1
		}
		require.NoError(t, put(s.db, "live", point.IDKey(), start.Unix(), v))
	}
	d, err := s.report(start)
	require.NoError(t, err)
	require.Len(t, d.Entries, 4)
	require.Len(t, d.Advice, 3)
	require.Contains(t, d.Advice[0].Text, "优先使用 · 同组顺位 1")
	require.Contains(t, d.Advice[1].Text, "仅作备用 · 同组顺位 2")
	require.Contains(t, d.Advice[1].Text, "缓存读取 65.0%")
	require.Contains(t, d.Advice[2].Text, "继续观察")
}

func TestLongProbeKeepsItsReservation(t *testing.T) {
	s, err := Open(context.Background(), ":memory:", "test", "")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	p := DefaultPlan()
	p.Group, p.Enabled, p.Model, p.Rounds = 2, true, "test", 120
	require.NoError(t, p.Validate())
	s.cfg.Plans = []Plan{p}
	now := time.Now().Unix()
	target := Target{Point: Point{Group: p.Group, Account: 1, Model: p.Model, Protocol: p.Protocol}}
	b := Batch{Targets: []Target{target}, Slots: 4, Collected: now / 30 * 30}
	u, err := s.syncBatch(b)
	require.NoError(t, err)
	require.Len(t, u.Jobs, 1)
	var l lease
	require.NoError(t, fetch(s.db, "lease", target.IDKey(), &l))
	l.Until = now - 1
	require.NoError(t, put(s.db, "lease", target.IDKey(), now, l))
	b.Running = []Point{target.Point}
	u, err = s.syncBatch(b)
	require.NoError(t, err)
	require.Empty(t, u.Jobs)
	var current lease
	require.NoError(t, fetch(s.db, "lease", target.IDKey(), &current))
	require.Equal(t, l.Job.ID, current.Job.ID)
	require.Greater(t, current.Until, now)
	r := Result{ID: l.Job.ID, Target: target, At: now, Calls: p.Rounds, Data: map[string]float64{"success": 100}}
	_, err = s.finish(r)
	require.NoError(t, err)
}
