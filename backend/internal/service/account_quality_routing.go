package service

import (
	"context"
	"math"
	"slices"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
)

// Read the same minute rollups and error exclusions as the channel status page.
// Shared thresholds are counted once for the entire group.
func (b *QualityBridge) routingWindows(ctx context.Context, c q.Config, observed int64) map[string]q.RoutingWindow {
	policies := map[int64]map[string]*q.RoutingPolicy{}
	var groups []int64
	var longest int
	for key, scope := range c.RoutingScopes() {
		if policies[scope.Group] == nil {
			groups = append(groups, scope.Group)
			policies[scope.Group] = map[string]*q.RoutingPolicy{}
		}
		policies[scope.Group][key] = scope.Policy
		longest = max(longest, scope.Policy.Minutes)
	}
	if len(groups) == 0 {
		return nil
	}
	slices.Sort(groups)
	end := time.Unix(observed, 0).UTC().Truncate(time.Minute)
	// Allow for the channel monitor's aggregation delay at the right edge.
	filter := ChannelMonitorV2Filter{Start: end.Add(-time.Duration(longest+q.ChannelMaxLag/60) * time.Minute), End: end, Bucket: time.Minute, RestrictGroups: true, AllowedGroupIDs: groups}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	matrix, err := b.monitor.Matrix(ctx, filter, ChannelMonitorV2GroupByPlatformGroup, true)
	if err != nil || matrix == nil || matrix.Coverage.DataThrough.IsZero() {
		return nil
	}
	through := matrix.Coverage.DataThrough.Truncate(time.Minute).Unix()
	out := map[string]q.RoutingWindow{}
	for _, row := range matrix.Items {
		if row.GroupID == nil {
			continue
		}
		series := make(map[int64]map[string]float64, len(row.Buckets))
		for _, point := range row.Buckets {
			if point.Metrics.RequestCount > 0 {
				series[point.BucketStart.Unix()] = channelRoutingMetrics(point)
			}
		}
		for key, policy := range policies[*row.GroupID] {
			out[key] = policy.Count(through, series)
		}
	}
	return out
}

func channelRoutingMetrics(point ChannelMonitorV2TrendPoint) map[string]float64 {
	m := point.Metrics
	pct := func(rate float64) float64 { return math.Round(rate*1e8) / 1e6 }
	values := map[string]float64{
		"success": pct(m.SuccessRate), "error": pct(m.ErrorRate),
		"rpm": m.RPM, "tpm": m.TPM, "tps": m.TPM / 60,
	}
	if point.Health.Score != nil {
		values["health"] = *point.Health.Score
	}
	if m.CacheRate != nil {
		values["cache"] = pct(*m.CacheRate)
	}
	if m.SyncCacheRate != nil {
		values["syncCache"] = pct(*m.SyncCacheRate)
	}
	if m.StreamCacheRate != nil {
		values["streamCache"] = pct(*m.StreamCacheRate)
	}
	latency := func(key string, l ChannelMonitorV2Latency) {
		if l.P50Ms != nil {
			values[key] = float64(*l.P50Ms) / 1000
		}
		if l.P90Ms != nil {
			values[key+"P90"] = float64(*l.P90Ms) / 1000
		}
		if l.P95Ms != nil {
			values[key+"P95"] = float64(*l.P95Ms) / 1000
		}
		if l.AvgMs != nil {
			values[key+"Avg"] = *l.AvgMs / 1000
		}
	}
	latency("first", m.TTFT)
	latency("duration", m.Duration)
	return values
}
