package service

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2SyncCacheCandlesKeepRealBoundsAndMissingSamples(t *testing.T) {
	at := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	id, otherID := int64(2), int64(9)
	point := func(minute int, rate *float64, count int64) ChannelMonitorV2TrendPoint {
		return ChannelMonitorV2TrendPoint{BucketStart: at.Add(time.Duration(minute) * time.Minute), Metrics: ChannelMonitorV2Metric{RequestCount: count, SyncCacheRate: rate}, Health: ChannelMonitorV2Health{Overall: "unknown"}}
	}
	rate := func(n float64) *float64 { return &n }
	matrix := &ChannelMonitorV2Matrix{Items: []ChannelMonitorV2MatrixRow{
		{Platform: "openai", GroupID: &id, Buckets: []ChannelMonitorV2TrendPoint{{BucketStart: at}, {BucketStart: at.Add(5 * time.Minute)}}},
		{Platform: "openai", GroupID: &otherID, Buckets: []ChannelMonitorV2TrendPoint{{BucketStart: at}}},
	}}
	samples := &ChannelMonitorV2Matrix{Items: []ChannelMonitorV2MatrixRow{
		{Platform: "openai", GroupID: &id, Buckets: []ChannelMonitorV2TrendPoint{
			point(4, rate(.6), 1), point(0, rate(.8), 20), point(1, rate(0), 20), point(2, rate(1), 20), point(3, nil, 20),
			point(5, rate(.9), 0), point(6, nil, 20), point(7, rate(math.NaN()), 20), point(8, rate(math.Inf(1)), 20), point(9, rate(1.1), 20), point(9, rate(-.1), 20),
		}},
		{Platform: "openai", GroupID: &otherID, Buckets: []ChannelMonitorV2TrendPoint{point(0, rate(.25), 20)}},
	}}
	channelMonitorV2AttachCandles(matrix, samples, 5*time.Minute, time.Minute, ChannelMonitorV2HealthThresholds{MinimumSample: 10, ErrorWeight: 1, CriticalErrorRate: 1})
	candle := matrix.Items[0].Buckets[0].SyncCacheCandle
	require.NotNil(t, candle)
	require.Equal(t, float64(80), candle.Open)
	require.Equal(t, float64(100), candle.High)
	require.Zero(t, candle.Low)
	require.Equal(t, float64(60), candle.Close)
	require.True(t, candle.LowSample)
	require.Equal(t, 60, candle.SampleSeconds)
	require.Nil(t, matrix.Items[0].Buckets[1].SyncCacheCandle)
	require.Equal(t, float64(25), matrix.Items[1].Buckets[0].SyncCacheCandle.Close)
	require.NotEqual(t, matrix.Items[0].Buckets[0].Candle.Close, candle.Close)
}

func TestChannelMonitorV2CandlesUseRealChronologicalSamples(t *testing.T) {
	at := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	id, otherID := int64(2), int64(9)
	thresholds := ChannelMonitorV2HealthThresholds{MinimumSample: 10, ErrorWeight: 1, CriticalErrorRate: 1}
	point := func(minute int, rate float64, count int64) ChannelMonitorV2TrendPoint {
		m := ChannelMonitorV2Metric{RequestCount: count, ErrorRate: rate}
		return ChannelMonitorV2TrendPoint{BucketStart: at.Add(time.Duration(minute) * time.Minute), Metrics: m, Health: ChannelMonitorV2HealthForWithThresholds(m, thresholds)}
	}
	matrix := &ChannelMonitorV2Matrix{Items: []ChannelMonitorV2MatrixRow{
		{Platform: "openai", GroupID: &id, Buckets: []ChannelMonitorV2TrendPoint{{BucketStart: at}, {BucketStart: at.Add(5 * time.Minute)}, {BucketStart: at.Add(10 * time.Minute)}}},
		{Platform: "openai", GroupID: &otherID, Buckets: []ChannelMonitorV2TrendPoint{{BucketStart: at}}},
	}}
	samples := &ChannelMonitorV2Matrix{Items: []ChannelMonitorV2MatrixRow{
		{Platform: "openai", GroupID: &id, Buckets: []ChannelMonitorV2TrendPoint{point(4, .2, 20), point(1, .8, 20), point(0, .5, 20), point(3, 0, 1), point(6, .4, 20), point(10, 0, 0)}},
		{Platform: "openai", GroupID: &otherID, Buckets: []ChannelMonitorV2TrendPoint{point(0, 1, 20)}},
	}}
	channelMonitorV2AttachCandles(matrix, samples, 5*time.Minute, time.Minute, thresholds)
	candle := matrix.Items[0].Buckets[0].Candle
	require.NotNil(t, candle)
	require.InDelta(t, 50, candle.Open, .00001)
	require.InDelta(t, 100, candle.High, .00001)
	require.InDelta(t, 20, candle.Low, .00001)
	require.InDelta(t, 80, candle.Close, .00001)
	require.True(t, candle.LowSample)
	require.Equal(t, 60, candle.SampleSeconds)
	require.InDelta(t, 60, matrix.Items[0].Buckets[1].Candle.Open, .00001)
	require.Equal(t, matrix.Items[0].Buckets[1].Candle.Open, matrix.Items[0].Buckets[1].Candle.Close)
	require.Nil(t, matrix.Items[0].Buckets[2].Candle, "no traffic must not become a zero score")
	require.Zero(t, matrix.Items[1].Buckets[0].Candle.Close, "separate groups must not mix")
	require.Equal(t, at.Add(4*time.Minute), samples.Items[0].Buckets[0].BucketStart, "input samples must remain unchanged")
}

type candleMatrixRepo struct {
	channelMonitorV2RepoStub
	filters []ChannelMonitorV2Filter
}

func (r *candleMatrixRepo) GetMatrix(_ context.Context, f ChannelMonitorV2Filter, _ ChannelMonitorV2Config, _ ChannelMonitorV2GroupBy, _ bool) (*ChannelMonitorV2Matrix, error) {
	r.filters = append(r.filters, f)
	id := int64(2)
	rate := .75
	m := ChannelMonitorV2Metric{RequestCount: 20, SuccessRequests: 20, SuccessRate: 1, SyncCacheRate: &rate}
	return &ChannelMonitorV2Matrix{Items: []ChannelMonitorV2MatrixRow{{Platform: "openai", GroupID: &id, Metrics: m, Buckets: []ChannelMonitorV2TrendPoint{{BucketStart: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), Metrics: m}}}}}, nil
}

func TestChannelMonitorV2CandlesPreserveScopeAndPublicRedaction(t *testing.T) {
	for _, test := range []struct{ bucket, step time.Duration }{{5 * time.Minute, time.Minute}, {time.Hour, 5 * time.Minute}, {12 * time.Hour, time.Hour}, {24 * time.Hour, 12 * time.Hour}} {
		r := &candleMatrixRepo{channelMonitorV2RepoStub: channelMonitorV2RepoStub{config: ChannelMonitorV2Config{Enabled: true}}}
		s := NewChannelMonitorV2Service(r)
		filter := ChannelMonitorV2Filter{Bucket: test.bucket, IncludeCandles: true, GroupIDs: []int64{2}, AllowedGroupIDs: []int64{2}, RestrictGroups: true}
		matrix, err := s.Matrix(context.Background(), filter, ChannelMonitorV2GroupByPlatformGroup, false)
		require.NoError(t, err)
		require.Len(t, r.filters, 2)
		require.Equal(t, test.step, r.filters[1].Bucket)
		require.False(t, r.filters[1].IncludeCandles)
		require.True(t, r.filters[1].RestrictGroups)
		require.Equal(t, filter.AllowedGroupIDs, r.filters[1].AllowedGroupIDs)
		require.NotNil(t, matrix.Items[0].Buckets[0].Candle)
		require.NotNil(t, matrix.Items[0].Buckets[0].SyncCacheCandle)
		require.Equal(t, float64(75), matrix.Items[0].Buckets[0].SyncCacheCandle.Close)
		require.Zero(t, matrix.Items[0].Metrics.RequestCount)
		require.Zero(t, matrix.Items[0].Buckets[0].Metrics.RequestCount)
	}
}
