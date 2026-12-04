package repository

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUsageEffectsPostgres(t *testing.T) {
	dsn := os.Getenv("OPS_SLA_TEST_DSN")
	if dsn == "" {
		t.Skip("set OPS_SLA_TEST_DSN for PostgreSQL receipt regression")
	}
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer func() { _ = admin.Close() }()
	schema := fmt.Sprintf("usage_effects_test_%d", time.Now().UnixNano())
	_, err = admin.Exec("CREATE SCHEMA " + schema)
	require.NoError(t, err)
	defer func() { _, _ = admin.Exec("DROP SCHEMA " + schema + " CASCADE") }()
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	_, err = db.Exec(`CREATE TABLE usage_logs(id BIGINT PRIMARY KEY,user_id BIGINT,api_key_id BIGINT,request_id TEXT,actual_cost NUMERIC(20,8));
INSERT INTO usage_logs VALUES(1,2,3,'request',0.08),(2,2,4,'request',0.10)`)
	require.NoError(t, err)
	migration, err := os.ReadFile("../../migrations/281_usage_log_effects.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(migration))
	require.NoError(t, err)
	repo := &usageLogRepository{db: db, sql: db}
	before, after := "0.10000000", "0.08000000"
	receipt := &service.UsageEffectWrite{UserID: 2, APIKeyID: 3, RequestID: "request", UsageEffect: service.UsageEffect{
		EffectID: "event/rule", EventID: "event", Kind: "cost", ItemID: 7, Value: "8折", CostBefore: &before, CostAfter: &after,
	}}
	var wg sync.WaitGroup
	errors := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errors <- repo.RecordEffect(context.Background(), receipt) }()
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		require.NoError(t, err)
	}
	conflict := *receipt
	conflict.Value = "9折"
	require.ErrorIs(t, repo.RecordEffect(context.Background(), &conflict), service.ErrUsageEffectConflict)
	wrong := *receipt
	wrong.APIKeyID = 99
	require.ErrorIs(t, repo.RecordEffect(context.Background(), &wrong), service.ErrUsageLogNotFound)
	logs := []service.UsageLog{{ID: 1}, {ID: 2}}
	require.NoError(t, repo.loadUsageLogEffects(context.Background(), logs))
	require.Len(t, logs[0].Effects, 1)
	require.Empty(t, logs[1].Effects)
	require.Equal(t, receipt.UsageEffect, logs[0].Effects[0])
	var actual string
	require.NoError(t, db.QueryRow("SELECT actual_cost::text FROM usage_logs WHERE id=1").Scan(&actual))
	require.Equal(t, "0.08000000", actual)
	_, err = db.Exec("DELETE FROM usage_logs WHERE id=1")
	require.NoError(t, err)
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM usage_log_effects").Scan(&count))
	require.Zero(t, count)
}
