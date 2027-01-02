package repository

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestAggregateMediaHistory(t *testing.T) {
	ctx := context.Background()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	cache := NewGatewayCache(client).(service.AggregateMediaHistory)
	failed := service.MediaOutcome{}
	done := service.MediaOutcome{Success: true, Spec: service.VideoGenerationSpec("720p", 8), Millis: 50000}
	write := func(task string, sample service.MediaOutcome) {
		t.Helper()
		require.NoError(t, cache.RecordMediaOutcome(ctx, 10, "shared", task, sample))
	}
	get := func() []service.MediaOutcome {
		t.Helper()
		rows, err := cache.MediaOutcomes(ctx, []int64{10, 20}, "shared")
		require.NoError(t, err)
		require.Empty(t, rows[20])
		return rows[10]
	}
	write("task", failed)
	write("task", failed)
	require.Equal(t, []service.MediaOutcome{failed}, get())
	write("task", done)
	write("task", failed)
	write("task", service.MediaOutcome{Success: true, Millis: 100})
	require.Equal(t, []service.MediaOutcome{done}, get())
	write("other", failed)
	require.ElementsMatch(t, []service.MediaOutcome{done, failed}, get())
	rows, err := cache.MediaOutcomes(ctx, []int64{10}, "other")
	require.NoError(t, err)
	require.Empty(t, rows)
	for i := range mediaHistoryLimit {
		write(strconv.Itoa(i), done)
	}
	require.Len(t, get(), mediaHistoryLimit)
	server.FastForward(25 * time.Hour)
	require.Empty(t, get())
}
