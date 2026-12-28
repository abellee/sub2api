package service

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/Wei-Shaw/sub2api/internal/schedulerd"
	s "github.com/Wei-Shaw/sub2api/internal/scheduling"
	"github.com/stretchr/testify/require"
)

func TestSchedulerBridgeModes(t *testing.T) {
	token := strings.Repeat("x", 32)
	server := httptest.NewServer(schedulerd.Handler(token, "test"))
	defer server.Close()
	t.Setenv("SCHEDULERD_URL", server.URL)
	t.Setenv("SCHEDULERD_TOKEN", token)
	path := filepath.Join(t.TempDir(), "mode")
	t.Setenv("SCHEDULERD_MODE_FILE", path)
	end := time.Now().Unix() / 60 * 60
	e := s.Evidence{Key: s.Key{Group: 7, Account: 1, Model: "m"}, Outputs: 100, Followups: 80, Cache: .95, First: 100, MedianMS: 1500, Slow: 25}
	source := s.Source{Group: 7, ID: 2}
	r := s.Request{Version: s.Version, Through: end, Accounts: []s.Evidence{e}, Trials: []s.Trial{{Source: source}}}
	checkLocal := func() {
		p := planPreferences(t.Context(), r)
		require.Nil(t, p.trials)
		require.Equal(t, e.Baseline(), p.groups[7][1]["m"].Score)
		require.Nil(t, p.groups[7][1]["m"].Bias)
	}
	for _, mode := range []string{"off", "shadow", "invalid"} {
		require.NoError(t, os.WriteFile(path, []byte(mode), 0600))
		checkLocal()
	}
	require.NoError(t, os.WriteFile(path, []byte("active\n"), 0600))
	p := planPreferences(t.Context(), r)
	b := QualityBridge{}
	b.watch.preferences.Store(p)
	targets := map[string]q.MonitorTarget{"x": {Target: q.Target{Point: q.Point{Group: 7}}, Members: []q.MonitorMember{{ID: 2}, {ID: 1}}}}
	b.attachPreferences(t.Context(), targets)
	require.True(t, targets["x"].TrialPlan.Focused)
	rating := targets["x"].Members[1].Ratings["m"]
	require.Less(t, rating.Score, e.Baseline())
	require.NotNil(t, rating.Bias)
	require.Equal(t, *rating.Bias, ratingDelta(rating, end))
	require.Zero(t, ratingDelta(rating, end+180))
	t.Setenv("SCHEDULERD_TOKEN", strings.Repeat("w", 32))
	checkLocal()
	server.Close()
	checkLocal()
}

func TestSchedulerBridgeRejectsPartialPlan(t *testing.T) {
	r := s.Request{Version: s.Version, Through: 100, Accounts: []s.Evidence{{Key: s.Key{Group: 7, Account: 2, Model: "m"}}}, Trials: []s.Trial{{Source: s.Source{Group: 7, ID: 2}}}}
	for _, bad := range []func(*s.Plan){
		func(p *s.Plan) { p.Through-- }, func(p *s.Plan) { p.Version++ }, func(p *s.Plan) { p.Ratings = nil },
		func(p *s.Plan) { p.Ratings[0].Account++ }, func(p *s.Plan) { p.Ratings[0].Model = "other" },
		func(p *s.Plan) { p.Ratings[0].Score = nil }, func(p *s.Plan) { *p.Ratings[0].Bias = 2 },
		func(p *s.Plan) { p.Trials[0].Weight = 6 }, func(p *s.Plan) { p.Trials[0].Focused = false },
		func(p *s.Plan) { p.Trials[0].Group++ }, func(p *s.Plan) { p.Trials = append(p.Trials, p.Trials[0]) },
	} {
		p := schedulerd.Build(r)
		require.NoError(t, validateSchedule(r, p, 101))
		require.Error(t, validateSchedule(r, p, 280))
		bad(&p)
		require.Error(t, validateSchedule(r, p, 101))
	}
}
