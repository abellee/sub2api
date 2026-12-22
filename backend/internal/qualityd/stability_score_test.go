package qualityd

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestStabilityScoring(t *testing.T) {
	p := DefaultPlan()
	for _, s := range Defaults().Schemes {
		for k, bounds := range stabilityBounds {
			require.Positive(t, s.Weights[k], "%s: %s", s.Name, k)
			grade := func(value float64) Grade {
				data := map[string]float64{k: value}
				if k == "reuse" {
					return s.realGrade(data)
				}
				return s.Grade(p, data)
			}
			good, bad := grade(bounds[0]), grade(bounds[1])
			require.Greater(t, good.Score, bad.Score, "%s: %s", s.Name, k)
			require.Equal(t, 100., good.Parts[k])
			require.Equal(t, 50., grade((bounds[0] + bounds[1]) / 2).Parts[k])
		}
	}
	s := Defaults().Schemes[0]
	s.Weights = map[string]float64{"reuseSpread": 60, "speedSpread": 40}
	s.Gates["reuseSpread"] = 80
	data := map[string]float64{"speedSpread": 0}
	g := s.Grade(p, data)
	require.Equal(t, 100., g.Score)
	require.Equal(t, .4, g.Coverage)
	require.False(t, g.Excluded)
	data["reuseSpread"] = 15
	g = s.Grade(p, data)
	require.Equal(t, 70., g.Score)
	require.True(t, g.Excluded)
	require.Equal(t, "reuseSpread", g.Reason)
	s.Disabled = []string{"reuseSpread"}
	g = s.Grade(p, data)
	require.Equal(t, 100., g.Score)
	require.False(t, g.Excluded)
	require.NotContains(t, g.Parts, "reuseSpread")
	c := Defaults()
	c.Schemes[0].Bounds["firstSpread"] = [2]float64{200, 10}
	require.Error(t, c.Validate())
}

func TestStabilityInRealMixedAndDailyScores(t *testing.T) {
	p := DefaultPlan()
	p.Model, p.Group, p.Enabled = "m", 2, true
	p.Mix = &Mix{Real: 60, Active: 40}
	point := Point{2, 1, p.Model, p.Protocol}
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, Zone)
	v := Live{Point: point, Bucket: start.Unix(), N: 20, Classified: true, Input: 2000, Read: 1800, Followups: 2, ReuseSamples: 2, ReuseSum: 185,
		Variation: &Variation{Reuse: SampleRange{N: 2, Min: 85, Max: 100}, First: SampleRange{N: 20, Min: 100, Max: 400}}}
	var h history
	h.add(v, v.Bucket+60, 5)
	h.add(Live{Source: 1, N: 80, Bucket: v.Bucket, ReuseSamples: 80, Variation: &Variation{Reuse: SampleRange{N: 80, Max: 100}}}, v.Bucket+60, 5)
	r := Row{Target: Target{Point: point}, Evidence: h.summarize(v.Bucket+60, 5), ActiveSamples: 1,
		ActiveMetrics: map[string]float64{"visibleSpread": 0, "reuseSpread": 0}}
	require.Equal(t, 1., r.Evidence.Confidence)
	require.Equal(t, 90., r.Evidence.Metrics["cache"])
	require.Equal(t, 92.5, r.Evidence.Metrics["reuse"])
	require.Equal(t, 85., r.Evidence.Metrics["minReuse"])
	require.Equal(t, 300., r.Evidence.Metrics["firstSpread"])
	require.Equal(t, 15., r.Evidence.Metrics["reuseSpread"])
	s := Defaults().Schemes[0]
	s.Weights = map[string]float64{"visibleSpread": 50, "reuseSpread": 50}
	s.Gates["reuseSpread"] = 75
	mixGrades(&r, p, s, nil)
	require.NotContains(t, r.Evidence.Parts, "visibleSpread")
	require.NotContains(t, r.Parts, "reuse")
	require.Equal(t, 50., r.RealScore)
	require.Equal(t, 100., r.Active)
	require.Equal(t, 70., r.Score)
	require.True(t, r.Excluded)
	require.Equal(t, "reuseSpread", r.Reason)

	server, err := Open(context.Background(), ":memory:", "test", "")
	require.NoError(t, err)
	defer server.Close()
	server.cfg.Plans = []Plan{p}
	server.cfg.Schemes[0] = s
	require.NoError(t, put(server.db, "live", "v", v.Bucket, v))
	require.NoError(t, put(server.db, "row", point.IDKey(), v.Bucket, r))
	d, err := server.report(start)
	require.NoError(t, err)
	require.Len(t, d.Entries, 1)
	require.Equal(t, 50., d.Entries[0].RealGrade.Parts["reuseSpread"])
	require.Len(t, d.Advice, 1)
	require.Equal(t, 50., d.Advice[0].Before.Score)
	require.Contains(t, d.Advice[0].Text, "历史复用率波动未通过")
}

func TestUpgradeStabilitySchemes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "quality.db")
	open := func() *Server {
		s, err := Open(context.Background(), path, "test", "")
		require.NoError(t, err)
		return s
	}
	s := open()
	c := legacyDefaults()
	c.Schemes[0].Gates["first"] = 0
	c.Schemes[1].Gates["speed"] = 40
	c.Schemes[2].Bounds["first"] = [2]float64{1000, 2000}
	c.Schemes[3].Name = "自定义"
	c.Schemes[4].Weights["first"], c.Schemes[4].Weights["success"] = 15, 10
	require.NoError(t, put(s.db, "config", "current", 1, c))
	require.NoError(t, s.Close())
	s = open()
	require.NoError(t, s.cfg.Validate())
	require.Equal(t, Defaults().Schemes[0], s.cfg.Schemes[0])
	for i := 1; i <= 4; i++ {
		require.Equal(t, 0., s.cfg.Schemes[i].Weights["firstSpread"])
		require.Equal(t, c.Schemes[i].Weights["first"], s.cfg.Schemes[i].Weights["first"])
	}
	require.Equal(t, 40., s.cfg.Schemes[1].Gates["speed"])
	require.Equal(t, c.Schemes[2].Bounds["first"], s.cfg.Schemes[2].Bounds["first"])
	require.NoError(t, s.save(s.cfg))
	require.NoError(t, s.Close())
	s = open()
	defer s.Close()
	require.NoError(t, s.cfg.Validate())
	require.Equal(t, 0., s.cfg.Schemes[3].Weights["speedSpread"])
}
