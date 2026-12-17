package repository

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"golang.org/x/sync/singleflight"
)

// Snapshot and Matrix read the same fleet totals. Models, display grouping,
// viewer redaction and candles are applied independently after these reads.
type channelMonitorV2Buckets struct {
	facts      []channelMonitorV2Fact
	histograms []channelMonitorV2Histogram
}

type channelMonitorV2BucketCache struct {
	mu      sync.Mutex
	entries map[string]*channelMonitorV2Buckets
	rows    int
	flight  singleflight.Group
}

func (c *channelMonitorV2BucketCache) get(key string) *channelMonitorV2Buckets {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.entries[key]
}

func (c *channelMonitorV2BucketCache) put(key string, data *channelMonitorV2Buckets) {
	const maxRows = 64000
	n := cap(data.facts) + cap(data.histograms)
	if n > maxRows {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil || len(c.entries) >= 32 || c.rows+n > maxRows {
		c.entries = make(map[string]*channelMonitorV2Buckets)
		c.rows = 0
	}
	c.entries[key] = data
	c.rows += n
}

func channelMonitorV2BucketKey(filter service.ChannelMonitorV2Filter, cfg service.ChannelMonitorV2Config, computedAt time.Time) string {
	groups, empty := channelMonitorV2ScopedGroupIDs(filter, cfg)
	slices.Sort(groups)
	// The watermark changes in the same transaction as the rollups.
	// Include the effective SQL scope, including empty vs unrestricted.
	key, _ := json.Marshal([]any{computedAt.UnixMicro(), cfg.Version, filter.Start.UnixMicro(),
		filter.End.UnixMicro(), filter.Bucket, channelMonitorV2EnabledPlatforms(cfg), filter.Platforms, filter.RestrictGroups, groups, empty})
	return string(key)
}

func (r *channelMonitorV2Repository) loadBuckets(ctx context.Context, filter service.ChannelMonitorV2Filter, cfg service.ChannelMonitorV2Config, computedAt time.Time) (*channelMonitorV2Buckets, error) {
	key := channelMonitorV2BucketKey(filter, cfg, computedAt)
	if data := r.buckets.get(key); data != nil {
		return data, nil
	}
	result := r.buckets.flight.DoChan(key, func() (any, error) {
		if data := r.buckets.get(key); data != nil {
			return data, nil
		}
		// A single disconnected viewer must not cancel every other viewer's read.
		readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		facts, err := r.loadFacts(readCtx, filter, cfg, true)
		if err != nil {
			return nil, err
		}
		histograms, err := r.loadHistograms(readCtx, filter, cfg, 0, true)
		if err != nil {
			return nil, err
		}
		data := &channelMonitorV2Buckets{facts: facts, histograms: histograms}
		r.buckets.put(key, data)
		return data, nil
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-result:
		if res.Err != nil {
			return nil, res.Err
		}
		return res.Val.(*channelMonitorV2Buckets), nil
	}
}
