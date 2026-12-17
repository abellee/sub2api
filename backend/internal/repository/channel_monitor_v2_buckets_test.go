package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2BucketScope(t *testing.T) {
	cfg := service.ChannelMonitorV2Config{Version: 1}
	at := time.Now().UTC()
	f := service.ChannelMonitorV2Filter{Start: at.Add(-time.Hour), End: at, Bucket: time.Minute, RestrictGroups: true, AllowedGroupIDs: []int64{3, 2}}
	key := channelMonitorV2BucketKey(f, cfg, at)
	require.Equal(t, []int64{3, 2}, f.AllowedGroupIDs)
	other := f
	other.IncludeCandles = true
	other.Models = []string{"other"}
	other.AllowedGroupIDs = []int64{2, 3}
	require.Equal(t, key, channelMonitorV2BucketKey(other, cfg, at))
	require.NotEqual(t, key, channelMonitorV2BucketKey(f, cfg, at.Add(time.Second)))
	for _, change := range []func(*service.ChannelMonitorV2Filter){
		func(f *service.ChannelMonitorV2Filter) { f.AllowedGroupIDs = []int64{2} },
		func(f *service.ChannelMonitorV2Filter) { f.AllowedGroupIDs = nil },
		func(f *service.ChannelMonitorV2Filter) { f.RestrictGroups = false },
		func(f *service.ChannelMonitorV2Filter) { f.GroupIDs = []int64{3} },
		func(f *service.ChannelMonitorV2Filter) { f.Platforms = []string{"openai"} },
		func(f *service.ChannelMonitorV2Filter) { f.Bucket = time.Hour },
		func(f *service.ChannelMonitorV2Filter) { f.Start = at },
		func(f *service.ChannelMonitorV2Filter) { f.End = at.Add(time.Hour) },
	} {
		other = f
		change(&other)
		require.NotEqual(t, key, channelMonitorV2BucketKey(other, cfg, at))
	}
	cfg.Version++
	require.NotEqual(t, key, channelMonitorV2BucketKey(f, cfg, at))
}

func TestChannelMonitorV2SharedBuckets(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	r := &channelMonitorV2Repository{db: db}
	at := time.Now().UTC().Truncate(time.Minute)
	f := service.ChannelMonitorV2Filter{Start: at.Add(-time.Hour), End: at, Bucket: time.Minute}
	cfg := service.ChannelMonitorV2Config{Version: 1, Platforms: []service.ChannelMonitorV2PlatformConfig{{Platform: "openai", Enabled: true}}}
	failure := errors.New("transient")
	mock.ExpectQuery("FROM channel_monitor_v2_metrics_1m").WillReturnError(failure)
	_, err = r.loadBuckets(context.Background(), f, cfg, at)
	require.ErrorIs(t, err, failure)
	expectPair := func() {
		mock.ExpectQuery("FROM channel_monitor_v2_metrics_1m").WillDelayFor(15 * time.Millisecond).WillReturnRows(sqlmock.NewRows([]string{"unused"}))
		mock.ExpectQuery("FROM channel_monitor_v2_latency_histograms_1m").WillReturnRows(sqlmock.NewRows([]string{"unused"}))
	}
	expectPair()
	results := make(chan error, 20)
	for range cap(results) {
		go func() {
			_, err := r.loadBuckets(context.Background(), f, cfg, at)
			results <- err
		}()
	}
	for range cap(results) {
		require.NoError(t, <-results)
	}
	_, err = r.loadBuckets(context.Background(), f, cfg, at)
	require.NoError(t, err)
	expectPair()
	_, err = r.loadBuckets(context.Background(), f, cfg, at.Add(time.Minute))
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}
