package service

import (
	"math"
	"sort"
	"time"
)

// Match the existing retention tiers; each candle uses real finer-grained scores.
func channelMonitorV2CandleSampleInterval(bucket time.Duration) time.Duration {
	switch {
	case bucket <= 5*time.Minute:
		return time.Minute
	case bucket <= time.Hour:
		return 5 * time.Minute
	case bucket <= 12*time.Hour:
		return time.Hour
	default:
		return 12 * time.Hour
	}
}

func channelMonitorV2AttachCandles(matrix, samples *ChannelMonitorV2Matrix, bucket, step time.Duration, thresholds ChannelMonitorV2HealthThresholds) {
	if samples == nil || bucket <= 0 {
		return
	}
	type key struct {
		platform, model string
		groupID         int64
	}
	rowKey := func(row ChannelMonitorV2MatrixRow) key {
		k := key{platform: row.Platform, model: row.Model}
		if row.GroupID != nil {
			k.groupID = *row.GroupID
		}
		return k
	}
	byRow := map[key]map[int64]*ChannelMonitorV2Candle{}
	syncByRow := map[key]map[int64]*ChannelMonitorV2Candle{}
	appendSample := func(candles map[int64]*ChannelMonitorV2Candle, stamp int64, score float64, lowSample bool) {
		candle := candles[stamp]
		if candle == nil {
			candle = &ChannelMonitorV2Candle{Open: score, High: score, Low: score, Close: score, SampleSeconds: int(step.Seconds())}
			candles[stamp] = candle
		}
		candle.Close = score
		candle.High = math.Max(candle.High, score)
		candle.Low = math.Min(candle.Low, score)
		candle.LowSample = candle.LowSample || lowSample
	}
	for _, row := range samples.Items {
		points := append([]ChannelMonitorV2TrendPoint(nil), row.Buckets...)
		sort.Slice(points, func(i, j int) bool { return points[i].BucketStart.Before(points[j].BucketStart) })
		candles := map[int64]*ChannelMonitorV2Candle{}
		syncCandles := map[int64]*ChannelMonitorV2Candle{}
		for _, point := range points {
			// Low-sample scores are estimates, clearly flagged instead of inventing gaps or OHLC.
			if point.Metrics.RequestCount <= 0 {
				continue
			}
			stamp := point.BucketStart.UTC().Truncate(bucket).Unix()
			lowSample := point.Health.Overall == "unknown"
			if rate := point.Metrics.SyncCacheRate; rate != nil && !math.IsNaN(*rate) && !math.IsInf(*rate, 0) && *rate >= 0 && *rate <= 1 {
				appendSample(syncCandles, stamp, *rate*100, lowSample)
			}
			scoring := thresholds
			scoring.MinimumSample = 1
			health := ChannelMonitorV2HealthForWithThresholds(point.Metrics, scoring)
			if health.Score == nil || math.IsNaN(*health.Score) || math.IsInf(*health.Score, 0) {
				continue
			}
			appendSample(candles, stamp, *health.Score, lowSample)
		}
		byRow[rowKey(row)] = candles
		syncByRow[rowKey(row)] = syncCandles
	}
	for i := range matrix.Items {
		row := &matrix.Items[i]
		for j := range row.Buckets {
			point := &row.Buckets[j]
			point.Candle = byRow[rowKey(*row)][point.BucketStart.UTC().Truncate(bucket).Unix()]
			point.SyncCacheCandle = syncByRow[rowKey(*row)][point.BucketStart.UTC().Truncate(bucket).Unix()]
		}
	}
}
