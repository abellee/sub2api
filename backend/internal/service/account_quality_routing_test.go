package service

import (
	"context"
	"testing"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/stretchr/testify/require"
)

type routingMonitorRepo struct {
	channelMonitorV2RepoStub
	calls  int
	filter ChannelMonitorV2Filter
}

func (r *routingMonitorRepo) GetMatrix(ctx context.Context, filter ChannelMonitorV2Filter, cfg ChannelMonitorV2Config, groupBy ChannelMonitorV2GroupBy, admin bool) (*ChannelMonitorV2Matrix, error) {
	r.calls++
	r.filter = filter
	return r.channelMonitorV2RepoStub.GetMatrix(ctx, filter, cfg, groupBy, admin)
}

func TestQualityRoutingUsesChannelGroupMinutes(t *testing.T) {
	end := time.Unix(1800000000, 0).UTC()
	repo := &routingMonitorRepo{}
	repo.config.Enabled = true
	metric := ChannelMonitorV2Metric{RequestCount: 10, CacheRate: new(.7), ErrorRate: .05, TTFT: ChannelMonitorV2Latency{P50Ms: new(int64(5000))}}
	point := func(minutes int, m ChannelMonitorV2Metric) ChannelMonitorV2TrendPoint {
		return ChannelMonitorV2TrendPoint{BucketStart: end.Add(time.Duration(minutes) * time.Minute), Metrics: m}
	}
	repo.matrix = &ChannelMonitorV2Matrix{
		Coverage: ChannelMonitorV2Coverage{DataThrough: end},
		Items: []ChannelMonitorV2MatrixRow{
			{GroupID: new(int64(2)), Buckets: []ChannelMonitorV2TrendPoint{
				point(-1, metric), point(-1, metric), point(-3, metric), point(-2, ChannelMonitorV2Metric{}), point(0, metric),
			}},
			{GroupID: new(int64(3)), Buckets: []ChannelMonitorV2TrendPoint{point(-1, ChannelMonitorV2Metric{RequestCount: 1, CacheRate: new(0.)})}},
		},
	}
	b := QualityBridge{monitor: NewChannelMonitorV2Service(repo)}
	p := q.DefaultPlan()
	p.Group, p.Model, p.Enabled, p.Route = 2, "a", true, true
	cfg := q.Config{Plans: []q.Plan{p}}
	require.Nil(t, b.routingWindows(context.Background(), cfg, end.Unix()))
	p.Routing = &q.RoutingPolicy{Enabled: true, Minutes: 5, Passes: 2, Failures: 2, Rules: []q.RoutingRule{
		{Metric: "cache", Threshold: new(70.)}, {Metric: "first", Threshold: new(5.)}, {Metric: "error", Threshold: new(5.)},
	}}
	other := p
	other.Protocol = "chat"
	other.Routing = &q.RoutingPolicy{Enabled: true, Minutes: 2, Passes: 1, Failures: 1, Rules: []q.RoutingRule{{Metric: "first", Threshold: new(4.)}}}
	secondGroup := p
	secondGroup.Group = 3
	off := p
	off.Group, off.Route = 4, false
	cfg.Plans = []q.Plan{p, other, secondGroup, off}
	cfg.PauseRouting = true
	require.Empty(t, b.routingWindows(context.Background(), cfg, end.Unix()))
	require.Zero(t, repo.calls)
	cfg.PauseRouting = false
	w := b.routingWindows(context.Background(), cfg, end.Add(2*time.Minute).Unix())
	require.Equal(t, 1, repo.calls)
	require.Equal(t, ChannelMonitorV2GroupByPlatformGroup, repo.group)
	require.True(t, repo.admin)
	require.True(t, repo.filter.RestrictGroups)
	require.Equal(t, []int64{2, 3}, repo.filter.AllowedGroupIDs)
	require.Equal(t, time.Minute, repo.filter.Bucket)
	require.Len(t, w, 3)
	require.Equal(t, end.Unix(), w[p.Key()].End)
	for _, v := range w[p.Key()].Counts {
		require.Equal(t, 2, v.Passes)
		require.Zero(t, v.Failures)
	}
	require.Equal(t, 1, w[other.Key()].Counts[0].Failures)
	require.Equal(t, 1, w[secondGroup.Key()].Counts[0].Failures)
	require.Nil(t, w[secondGroup.Key()].Counts[1].Last)
	shared := *p.Routing
	shared.Match = "all"
	cfg.GroupRouting = map[int64]*q.RoutingPolicy{2: &shared}
	w = b.routingWindows(context.Background(), cfg, end.Unix())
	require.Len(t, w, 2)
	require.Equal(t, 2, w["group/2"].Combined.Passes)
	require.NotContains(t, w, p.Key())
	require.NotContains(t, w, other.Key())
	require.Nil(t, w[secondGroup.Key()].Combined)
	require.Equal(t, 1, w[secondGroup.Key()].Counts[0].Failures)
	repo.config.Enabled = false
	require.Nil(t, b.routingWindows(context.Background(), cfg, end.Unix()))
}

func TestQualityRoutingMetricUnits(t *testing.T) {
	latency := ChannelMonitorV2Latency{P50Ms: new(int64(400)), P90Ms: new(int64(600)), P95Ms: new(int64(750)), AvgMs: new(510.)}
	v := channelRoutingMetrics(ChannelMonitorV2TrendPoint{
		Metrics: ChannelMonitorV2Metric{RPM: 3, TPM: 1200, SuccessRate: .95, ErrorRate: .05, SyncCacheRate: new(.29), StreamCacheRate: new(0.), TTFT: latency, Duration: latency},
		Health:  ChannelMonitorV2Health{Score: new(95.)},
	})
	require.Equal(t, map[string]float64{
		"rpm": 3, "tpm": 1200, "tps": 20, "success": 95, "error": 5, "syncCache": 29, "streamCache": 0, "health": 95,
		"first": .4, "firstP90": .6, "firstP95": .75, "firstAvg": .51,
		"duration": .4, "durationP90": .6, "durationP95": .75, "durationAvg": .51,
	}, v)
}
