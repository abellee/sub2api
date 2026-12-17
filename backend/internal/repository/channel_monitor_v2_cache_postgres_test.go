package repository

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func monitorPostgresDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("OPS_SLA_TEST_DSN")
	if dsn == "" {
		t.Skip("set OPS_SLA_TEST_DSN to a disposable PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	schema := fmt.Sprintf("monitor_cache_%d", time.Now().UnixNano())
	_, err = db.ExecContext(ctx, "CREATE SCHEMA "+schema+"; SET search_path TO "+schema)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE") })
	return db
}

func TestChannelMonitorV2SplitCachePostgres(t *testing.T) {
	db := monitorPostgresDB(t)
	ctx := context.Background()
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	exec(`CREATE TABLE groups(id bigint PRIMARY KEY, name text);
CREATE TABLE accounts(id bigint PRIMARY KEY);
CREATE TABLE usage_logs(id bigserial PRIMARY KEY, request_id text, user_id bigint DEFAULT 2,
group_id bigint, account_id bigint, created_at timestamptz NOT NULL, actual_cost numeric DEFAULT 1, total_cost numeric DEFAULT 0,
request_type smallint, stream boolean DEFAULT FALSE, openai_ws_mode boolean DEFAULT FALSE,
input_tokens bigint DEFAULT 0, output_tokens bigint DEFAULT 0, cache_creation_tokens bigint DEFAULT 0,
cache_read_tokens bigint DEFAULT 0, first_token_ms bigint, duration_ms bigint);`)
	for _, name := range []string{"194_channel_monitor_v2.sql", "199_channel_monitor_v2_fixed_rollups.sql", "280_channel_monitor_cache_request_types.sql"} {
		body, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		exec(string(body))
	}
	// The worker resumes at the cursor; starting at now leaves no recent gap.
	var cursor time.Time
	require.NoError(t, db.QueryRowContext(ctx, "SELECT backfill_cursor FROM channel_monitor_v2_watermarks WHERE id=1").Scan(&cursor))
	require.WithinDuration(t, time.Now().UTC(), cursor, time.Minute)
	at := time.Now().UTC().Truncate(time.Hour)
	exec(`INSERT INTO usage_logs(created_at, request_type, stream, openai_ws_mode, input_tokens, cache_creation_tokens, cache_read_tokens, actual_cost) VALUES
($1, 1, TRUE, FALSE, 60, 20, 20, 1),
($1, NULL, FALSE, FALSE, 100, 0, 0, 1),
($1, 2, FALSE, FALSE, 20, 20, 60, 1),
($1, 0, TRUE, FALSE, 10, 0, 90, 1),
($1, 3, TRUE, TRUE, 0, 0, 10000, 1),
($1, 0, TRUE, TRUE, 0, 0, 10000, 1),
($1, 5, TRUE, FALSE, 0, 0, 10000, 1),
($1, 4, FALSE, FALSE, 0, 0, 10000, 1),
($1, 1, FALSE, FALSE, 0, 0, 10000, 0)`, at)
	end := at.Add(time.Minute)
	exec(fmt.Sprintf(channelMonitorV2UsageMetricsSQL, "'openai'", "'model'"), at, end)
	exec(fmt.Sprintf(channelMonitorV2UserMetricsSQL, "'openai'", "'model'"), at, end)
	r := &channelMonitorV2Repository{db: db}
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	require.NoError(t, r.recomputeFixedRollups(ctx, tx, at.Add(-24*time.Hour), at.Add(24*time.Hour)))
	require.NoError(t, tx.Commit())
	for _, table := range []string{"channel_monitor_v2_metrics_1m", "channel_monitor_v2_user_metrics_1m", "channel_monitor_v2_metrics_rollup", "channel_monitor_v2_user_metrics_rollup"} {
		rows, err := db.QueryContext(ctx, "SELECT sync_cache_read_tokens,sync_cache_total_tokens,stream_cache_read_tokens,stream_cache_total_tokens FROM "+table)
		require.NoError(t, err)
		count := 0
		for rows.Next() {
			var syncRead, syncTotal, streamRead, streamTotal int64
			require.NoError(t, rows.Scan(&syncRead, &syncTotal, &streamRead, &streamTotal))
			require.Equal(t, []int64{20, 200, 150, 200}, []int64{syncRead, syncTotal, streamRead, streamTotal}, table)
			count++
		}
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close())
		if table == "channel_monitor_v2_metrics_1m" || table == "channel_monitor_v2_user_metrics_1m" {
			require.Equal(t, 1, count)
		} else {
			require.Equal(t, 4, count)
		}
	}
	for _, bucket := range []time.Duration{time.Minute, 5 * time.Minute, time.Hour, 12 * time.Hour, 24 * time.Hour} {
		facts, err := r.loadFacts(ctx, service.ChannelMonitorV2Filter{Start: at.Add(-24 * time.Hour), End: at.Add(24 * time.Hour), Bucket: bucket}, service.ChannelMonitorV2Config{Platforms: []service.ChannelMonitorV2PlatformConfig{{Platform: "openai", Enabled: true}}}, false)
		require.NoError(t, err)
		require.Len(t, facts, 1)
		acc := newMetricAccumulator()
		acc.addFact(facts[0])
		metric := acc.metric(1, false)
		require.InDelta(t, .1, *metric.SyncCacheRate, .000001)
		require.InDelta(t, .75, *metric.StreamCacheRate, .000001)
	}
}

func TestChannelMonitorV2ErrorWindowPostgres(t *testing.T) {
	db := monitorPostgresDB(t)
	body, err := migrations.FS.ReadFile("194_channel_monitor_v2.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(body))
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE groups(id bigint PRIMARY KEY, platform text);
        CREATE TABLE accounts(id bigint PRIMARY KEY, platform text);
        INSERT INTO groups VALUES(2, 'composite');
        INSERT INTO accounts VALUES(2, 'openai');
        CREATE TABLE ops_error_logs (
            id bigserial PRIMARY KEY, created_at timestamptz, request_id text, is_count_tokens boolean DEFAULT false,
            group_id bigint DEFAULT 2, account_id bigint DEFAULT 2, user_id bigint DEFAULT 2,
            platform text DEFAULT 'composite', requested_model text, model text DEFAULT 'm',
            error_type text, error_owner text, status_code int, upstream_status_code int,
            error_source text, error_message text, upstream_error_message text, upstream_error_detail text,
            error_body text, upstream_errors jsonb);
        INSERT INTO ops_error_logs(created_at, request_id, status_code, is_count_tokens, error_type, upstream_errors) VALUES
        ('2026-01-01 09:59:59+00','old',500,false,NULL,NULL),
        ('2026-01-01 10:00:00+00','old',200,false,NULL,NULL),
        ('2026-01-01 09:59:59+00','retry',403,false,NULL,NULL),
        ('2026-01-01 10:00:00+00','retry',500,false,NULL,NULL),
        ('2026-01-01 10:00:05+00','retry',404,false,NULL,NULL),
        ('2026-01-01 10:00:05+00','retry',429,false,NULL,'[{},{}]'),
        ('2026-01-01 10:00:10+00','retry',401,true,NULL,NULL),
        ('2026-01-01 10:00:00+00',NULL,401,false,NULL,NULL),
        ('2026-01-01 10:00:01+00','',401,false,NULL,NULL),
        ('2026-01-01 10:00:02+00','',401,false,NULL,NULL),
        ('2026-01-01 10:00:59+00','policy',200,false,'cyber_policy',NULL),
        ('2026-01-01 10:01:00+00','after',502,false,NULL,NULL)`)
	require.NoError(t, err)
	at := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	_, err = db.Exec(channelMonitorV2ErrorAggregationSQL, at, at.Add(time.Minute))
	require.NoError(t, err)
	var total, attempts, affected, personal int
	err = db.QueryRow(`SELECT m.error_requests,m.upstream_attempt_count,m.upstream_affected_requests,u.error_requests
        FROM channel_monitor_v2_metrics_1m m JOIN channel_monitor_v2_user_metrics_1m u USING(bucket_start,platform,group_id,model)
        WHERE platform='openai' AND group_id=2 AND user_id=2 AND bucket_start=$1`, at).Scan(&total, &attempts, &affected, &personal)
	require.NoError(t, err)
	require.Equal(t, []int{5, 2, 1, 5}, []int{total, attempts, affected, personal})
	var categories string
	err = db.QueryRow(`SELECT string_agg(error_category || '=' || error_requests, ',' ORDER BY error_category) FROM channel_monitor_v2_error_metrics_1m`).Scan(&categories)
	require.NoError(t, err)
	require.Equal(t, "authentication=3,content_policy=1,rate_or_capacity=1", categories)
}
