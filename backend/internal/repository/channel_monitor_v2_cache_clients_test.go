package repository

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2CacheClientsRejectsUnauthorizedGroupWithoutQueries(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	r := &channelMonitorV2Repository{db: db}
	for _, allowed := range [][]int64{nil, {3}} {
		result, err := r.GetCacheClients(context.Background(), service.ChannelMonitorV2Filter{
			GroupIDs: []int64{2}, RestrictGroups: true, AllowedGroupIDs: allowed,
		}, service.ChannelMonitorV2Config{GroupIDs: []int64{2}})
		require.NoError(t, err)
		require.Empty(t, result.Items)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestChannelMonitorV2CacheClientsPostgres(t *testing.T) {
	dsn := os.Getenv("OPS_SLA_TEST_DSN")
	if dsn == "" {
		t.Skip("set OPS_SLA_TEST_DSN to a disposable PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	schema := fmt.Sprintf("monitor_clients_%d", time.Now().UnixNano())
	_, err = db.ExecContext(ctx, "CREATE SCHEMA "+schema+"; SET search_path TO "+schema)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = db.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE") })
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	exec(`CREATE TABLE groups(id bigint PRIMARY KEY, platform text);
CREATE TABLE accounts(id bigint PRIMARY KEY, platform text);
CREATE TABLE usage_logs(id bigserial PRIMARY KEY, user_id bigint DEFAULT 2, request_id text,
group_id bigint, account_id bigint, created_at timestamptz NOT NULL, actual_cost numeric DEFAULT 1, total_cost numeric DEFAULT 0,
request_type smallint, stream boolean DEFAULT FALSE, openai_ws_mode boolean DEFAULT FALSE,
input_tokens bigint DEFAULT 0, cache_creation_tokens bigint DEFAULT 0, cache_read_tokens bigint DEFAULT 0, user_agent text);
CREATE TABLE channel_monitor_v2_watermarks(id smallint PRIMARY KEY, usage_coverage_start timestamptz,
error_coverage_start timestamptz, data_through timestamptz, last_successful_at timestamptz, backfill_cursor timestamptz);
INSERT INTO groups VALUES (2,'openai'),(3,'anthropic'),(9,'openai');`)
	for ua, want := range map[string]string{
		"CODEX_DESKTOP/1.0": "Codex Desktop", "codex_vscode/1.0": "Codex VS Code",
		"codex_cli_rs/1.0": "Codex", "Claude Code/2.0": "Claude Code",
		"claude-cli/2.0": "Claude Code", "opencode/1.0": "OpenCode",
		"Cursor/1.0": "Cursor", "roo-code/1.0": "Roo Code", "cline/1.0": "Cline",
		"CherryStudio/1.0": "Cherry Studio", "gemini-cli/1.0": "Gemini CLI",
		"OpenAI-Python/1.0": "Python SDK", "Anthropic/Python 1.0": "Python SDK",
		"OpenAI/JS 1.0": "JavaScript SDK", "Anthropic/JS 1.0": "JavaScript SDK",
		"curl/8.0": "curl", "custom-private-identity": "other", "  ": "unknown",
	} {
		var got string
		require.NoError(t, db.QueryRowContext(ctx, "SELECT "+channelMonitorV2ClientSQL+" FROM (SELECT $1::text AS user_agent) ul", ua).Scan(&got))
		require.Equal(t, want, got, ua)
	}
	at := time.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour)
	end := at.Add(time.Hour)
	exec(`INSERT INTO channel_monitor_v2_watermarks VALUES (1,$1,$1,$2,$2,$1)`, at, end)
	exec(`INSERT INTO usage_logs(group_id,created_at,request_type,stream,openai_ws_mode,user_agent,input_tokens,cache_creation_tokens,cache_read_tokens,actual_cost) VALUES
(2,$1,1,TRUE,FALSE,'codex_cli_rs/1.0',60,20,20,1),
(2,$1,1,FALSE,FALSE,'codex_cli_rs/2.0',100,0,0,1),
(2,$1,NULL,FALSE,FALSE,'claude-cli/2.1',600,0,200,1),
(2,$1,2,FALSE,FALSE,'curl/8.0',50,0,50,1),
(2,$1,0,TRUE,FALSE,NULL,300,0,0,1),
(2,$1,2,TRUE,FALSE,'private-custom-agent/secret',100,0,0,1),
(2,$1,3,TRUE,TRUE,'codex_cli_rs/1.0',10000,0,0,1),
(2,$1,0,TRUE,TRUE,'codex_cli_rs/1.0',10000,0,0,1),
(2,$1,5,TRUE,FALSE,'codex_cli_rs/1.0',10000,0,0,1),
(2,$1,1,FALSE,FALSE,'codex_cli_rs/1.0',10000,0,0,0),
(2,$1,1,FALSE,FALSE,'codex_cli_rs/1.0',0,0,0,1),
(9,$1,1,FALSE,FALSE,'codex_cli_rs/1.0',10000,0,0,1),
(3,$1,1,FALSE,FALSE,'codex_cli_rs/1.0',10000,0,0,1),
(2,$2,1,FALSE,FALSE,'codex_cli_rs/1.0',10000,0,0,1)`, at, end)
	r := &channelMonitorV2Repository{db: db}
	filter := service.ChannelMonitorV2Filter{Start: at, End: end, Bucket: 5 * time.Minute, GroupIDs: []int64{2}, RestrictGroups: true, AllowedGroupIDs: []int64{2}}
	cfg := service.ChannelMonitorV2Config{GroupIDs: []int64{2, 3}, Platforms: []service.ChannelMonitorV2PlatformConfig{{Platform: "openai", Enabled: true}}}
	result, err := r.GetCacheClients(ctx, filter, cfg)
	require.NoError(t, err)
	require.Len(t, result.Items, 5)
	want := map[string][2]float64{"sync/Codex": {2.0 / 3, .2}, "sync/Claude Code": {1.0 / 3, .8}, "stream/curl": {1.0 / 3, .2}, "stream/unknown": {1.0 / 3, .6}, "stream/other": {1.0 / 3, .2}}
	rates := map[string]float64{"sync/Codex": .1, "sync/Claude Code": .25, "stream/curl": .5, "stream/unknown": 0, "stream/other": 0}
	for _, item := range result.Items {
		shares, ok := want[item.RequestType+"/"+item.Client]
		require.True(t, ok, "unexpected or private client label: %s", item.Client)
		require.InDelta(t, shares[0], item.RequestShare, .000001)
		require.InDelta(t, shares[1], item.InputTokenShare, .000001)
		require.InDelta(t, rates[item.RequestType+"/"+item.Client], item.CacheRate, .000001)
	}
	// Do not mix unrebuilt history into the clients behind the displayed split rates.
	exec(`UPDATE channel_monitor_v2_watermarks SET backfill_cursor=$1`, at.Add(30*time.Minute))
	exec(`INSERT INTO usage_logs(group_id,created_at,request_type,user_agent,input_tokens) VALUES (2,$1,1,'Cursor/1.0',100)`, at.Add(45*time.Minute))
	result, err = r.GetCacheClients(ctx, filter, cfg)
	require.NoError(t, err)
	require.False(t, result.Coverage.CoverageComplete)
	require.Equal(t, at.Add(30*time.Minute), result.Coverage.CoverageStart)
	require.Equal(t, []service.ChannelMonitorV2CacheClient{{RequestType: "sync", Client: "Cursor", RequestShare: 1, InputTokenShare: 1}}, result.Items)
	filter.AllowedGroupIDs = []int64{9}
	result, err = r.GetCacheClients(ctx, filter, cfg)
	require.NoError(t, err)
	require.Empty(t, result.Items)
}
