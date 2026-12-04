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

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func creditPostgres(t *testing.T) *sql.DB {
	t.Helper()
	require.NoError(t, timezone.Init("UTC"))
	dsn := os.Getenv("OPS_SLA_TEST_DSN")
	if dsn == "" {
		t.Skip("set OPS_SLA_TEST_DSN")
	}
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	schema := fmt.Sprintf("usage_credit_test_%d", time.Now().UnixNano())
	_, err = admin.Exec("CREATE SCHEMA " + schema)
	require.NoError(t, err)
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close(); _, _ = admin.Exec("DROP SCHEMA " + schema + " CASCADE"); _ = admin.Close() })
	_, err = db.Exec(`CREATE TABLE users(id BIGINT PRIMARY KEY,balance NUMERIC(20,8),updated_at TIMESTAMPTZ);
 INSERT INTO users VALUES(2,10,NOW());
 CREATE TABLE user_subscriptions(id BIGINT PRIMARY KEY,user_id BIGINT,daily_usage_usd NUMERIC(20,8),weekly_usage_usd NUMERIC(20,8),monthly_usage_usd NUMERIC(20,8),daily_window_start TIMESTAMPTZ,weekly_window_start TIMESTAMPTZ,monthly_window_start TIMESTAMPTZ,updated_at TIMESTAMPTZ);
 CREATE TABLE usage_logs(id BIGINT PRIMARY KEY,user_id BIGINT,api_key_id BIGINT,request_id TEXT,actual_cost NUMERIC(20,10),total_cost NUMERIC(20,10),billing_type INTEGER DEFAULT 0,subscription_id BIGINT,group_id BIGINT,created_at TIMESTAMPTZ DEFAULT NOW(),input_tokens INTEGER DEFAULT 10,output_tokens INTEGER DEFAULT 5,cache_creation_tokens INTEGER DEFAULT 0,cache_read_tokens INTEGER DEFAULT 0,duration_ms INTEGER DEFAULT 10,account_stats_cost NUMERIC(20,10),account_rate_multiplier NUMERIC(20,8));
 INSERT INTO usage_logs(id,user_id,api_key_id,request_id,actual_cost,total_cost) VALUES(1,2,3,'request',0.1,0.2);
 CREATE TABLE usage_billing_dedup(request_id TEXT,api_key_id BIGINT,created_at TIMESTAMPTZ);
 CREATE TABLE usage_billing_dedup_archive(LIKE usage_billing_dedup);
 INSERT INTO usage_billing_dedup SELECT request_id,api_key_id,created_at FROM usage_logs;`)
	require.NoError(t, err)
	for _, name := range []string{"281_usage_log_effects.sql", "282_usage_credit_settlements.sql", "034_usage_dashboard_aggregation_tables.sql"} {
		raw, err := os.ReadFile("../../migrations/" + name)
		require.NoError(t, err)
		_, err = db.Exec(string(raw))
		require.NoError(t, err)
	}
	_, err = db.Exec(`ALTER TABLE usage_dashboard_hourly ADD COLUMN account_cost NUMERIC(20,10) DEFAULT 0;ALTER TABLE usage_dashboard_daily ADD COLUMN account_cost NUMERIC(20,10) DEFAULT 0;`)
	require.NoError(t, err)
	return db
}
func creditRequest() *service.UsageCreditRequest {
	return &service.UsageCreditRequest{UserID: 2, APIKeyID: 3, RequestID: "request", EffectID: "credit/one", EventID: "billing", ItemID: 7, Amount: "0.06000000", RemainingCredit: "0.94000000"}
}

func TestUsageCreditWalletAtomicIdempotencyAndRetention(t *testing.T) {
	db := creditPostgres(t)
	repo := &usageLogRepository{db: db, sql: db}
	ctx := context.Background()
	request := creditRequest()
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := repo.ApplyUsageCredit(ctx, request); errs <- err }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	var balance, actual, total string
	require.NoError(t, db.QueryRow(`SELECT balance::text FROM users WHERE id=2`).Scan(&balance))
	require.Equal(t, "10.06000000", balance)
	require.NoError(t, db.QueryRow(`SELECT actual_cost::text,total_cost::text FROM usage_logs WHERE id=1`).Scan(&actual, &total))
	require.Equal(t, "0.0400000000", actual)
	require.Equal(t, "0.2000000000", total)
	logs := []service.UsageLog{{ID: 1}}
	require.NoError(t, repo.loadUsageLogEffects(ctx, logs))
	require.Len(t, logs[0].Effects, 1)
	require.Equal(t, "-$0.06", logs[0].Effects[0].Value)
	require.Equal(t, "0.94000000", *logs[0].Effects[0].RemainingCredit)
	wrong := *request
	wrong.EffectID = "credit/two"
	_, err := repo.ApplyUsageCredit(ctx, &wrong)
	require.ErrorIs(t, err, service.ErrUsageEffectConflict)
	wrong = *request
	wrong.Amount = "0.05"
	_, err = repo.ApplyUsageCredit(ctx, &wrong)
	require.ErrorIs(t, err, service.ErrUsageEffectConflict)
	wrong = *request
	wrong.EffectID = "other"
	wrong.APIKeyID = 4
	_, err = repo.ApplyUsageCredit(ctx, &wrong)
	require.ErrorIs(t, err, service.ErrUsageLogNotFound)
	// Old dashboard buckets are refreshed durably, independently of the normal lookback.
	agg := newDashboardAggregationRepositoryWithSQL(db)
	require.NoError(t, agg.RefreshUsageCreditStats(ctx))
	var stats string
	require.NoError(t, db.QueryRow(`SELECT actual_cost::text FROM usage_dashboard_hourly`).Scan(&stats))
	require.Equal(t, "0.0400000000", stats)
	_, err = db.Exec(`DELETE FROM usage_logs`)
	require.NoError(t, err)
	_, err = repo.ApplyUsageCredit(ctx, request)
	require.NoError(t, err)
	require.NoError(t, db.QueryRow(`SELECT balance::text FROM users WHERE id=2`).Scan(&balance))
	require.Equal(t, "10.06000000", balance)
}
func TestUsageCreditRollbackAndFullCreditStillCounted(t *testing.T) {
	db := creditPostgres(t)
	repo := &usageLogRepository{db: db, sql: db}
	ctx := context.Background()
	request := creditRequest()
	_, err := db.Exec(`CREATE FUNCTION reject_credit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test failure'; END $$;CREATE TRIGGER reject_credit BEFORE INSERT ON usage_credit_settlements FOR EACH ROW EXECUTE FUNCTION reject_credit();`)
	require.NoError(t, err)
	_, err = repo.ApplyUsageCredit(ctx, request)
	require.Error(t, err)
	var balance, actual string
	var receipts int
	require.NoError(t, db.QueryRow(`SELECT balance::text FROM users WHERE id=2`).Scan(&balance))
	require.Equal(t, "10.00000000", balance)
	require.NoError(t, db.QueryRow(`SELECT actual_cost::text FROM usage_logs WHERE id=1`).Scan(&actual))
	require.Equal(t, "0.1000000000", actual)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM usage_log_effects`).Scan(&receipts))
	require.Zero(t, receipts)
	_, err = db.Exec(`DROP TRIGGER reject_credit ON usage_credit_settlements`)
	require.NoError(t, err)
	request.Amount = "0.10000000"
	_, err = repo.ApplyUsageCredit(ctx, request)
	require.NoError(t, err)
	var count int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM usage_logs ul WHERE `+usageLogSuccessFilterUL).Scan(&count))
	require.Equal(t, 1, count)
}
func TestUsageCreditSubscriptionDoesNotRefundNewWindow(t *testing.T) {
	db := creditPostgres(t)
	repo := &usageLogRepository{db: db, sql: db}
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO user_subscriptions VALUES(5,2,0.5,1,2,NOW()+INTERVAL '1 hour',NOW()-INTERVAL '1 day',NOW()-INTERVAL '1 day',NOW());UPDATE usage_logs SET billing_type=1,subscription_id=5,group_id=27 WHERE id=1;`)
	require.NoError(t, err)
	result, err := repo.ApplyUsageCredit(ctx, creditRequest())
	require.NoError(t, err)
	require.True(t, result.SubscriptionBill)
	require.Equal(t, int64(27), result.GroupID)
	var day, week, month, balance string
	require.NoError(t, db.QueryRow(`SELECT daily_usage_usd::text,weekly_usage_usd::text,monthly_usage_usd::text FROM user_subscriptions WHERE id=5`).Scan(&day, &week, &month))
	require.Equal(t, "0.50000000", day)
	require.Equal(t, "0.94000000", week)
	require.Equal(t, "1.94000000", month)
	require.NoError(t, db.QueryRow(`SELECT balance::text FROM users WHERE id=2`).Scan(&balance))
	require.Equal(t, "10.00000000", balance)
}
