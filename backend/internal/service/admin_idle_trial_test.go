package service

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestIdleTrialBalancesPostgres(t *testing.T) {
	dsn := os.Getenv("IDLE_TRIAL_TEST_DSN")
	if dsn == "" {
		t.Skip("set IDLE_TRIAL_TEST_DSN for the isolated PostgreSQL schema test")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer db.Close()
	// Each DB connection uses the same isolated schema so we can race two admins.
	schema := fmt.Sprintf("ember_test_%d", time.Now().UnixNano())
	_, err = db.Exec("CREATE SCHEMA " + schema)
	require.NoError(t, err)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	local, err := sql.Open("postgres", dsn+" search_path="+schema)
	require.NoError(t, err)
	defer local.Close()
	db = local
	for _, name := range []string{"290_ember_pool.sql", "291_ember_last_usage.sql"} {
		migration, err := os.ReadFile("../../migrations/" + name)
		require.NoError(t, err)
		_, err = db.Exec(string(migration))
		require.NoError(t, err)
	}
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	svc := &adminServiceImpl{entClient: client}
	ctx := context.Background()
	_, err = db.Exec(`
        CREATE TABLE users (id bigint primary key, frozen_balance numeric default 0, updated_at timestamptz, email text, username text, balance numeric(20,8),
            role text default 'user', total_recharged numeric default 0, deleted_at timestamptz);
        CREATE TABLE redeem_codes (code varchar(32) unique, used_by bigint, value numeric(20,8), notes text, type text default 'admin_balance',
            status text default 'used', used_at timestamptz default now() - interval '360 hours', created_at timestamptz default now());
        CREATE TABLE payment_orders (user_id bigint, status text, paid_at timestamptz, order_type text default 'balance');
        CREATE TABLE user_affiliate_ledger (user_id bigint, action text);
        CREATE TABLE api_keys (user_id bigint, last_used_at timestamptz, id bigserial primary key, deleted_at timestamptz);
        CREATE TABLE usage_billing_dedup (api_key_id bigint, created_at timestamptz);
        CREATE TABLE usage_billing_dedup_archive (api_key_id bigint, created_at timestamptz);
        CREATE TABLE usage_dashboard_hourly_users (user_id bigint, bucket_start timestamptz);
        CREATE TABLE usage_logs (user_id bigint, created_at timestamptz);
        CREATE TABLE usage_dashboard_daily_users (user_id bigint, bucket_date date);
        INSERT INTO users(id,email,username,balance) SELECT i, i||'@example.test', 'u'||i, 1 FROM generate_series(1,38) i;
        INSERT INTO redeem_codes(used_by,value,notes) SELECT id,1,'抽奖活动: 新用户注册礼 +1' FROM users WHERE id<>36;
        UPDATE redeem_codes SET notes='抽奖活动: 新用户注册礼-上午场 +0.5' WHERE used_by=2;
        UPDATE redeem_codes SET notes='抽奖活动: 新用户注册礼-下午场 +0.5' WHERE used_by=3;
        UPDATE redeem_codes SET notes='抽奖活动: 新用户注册礼-晚间场 +0.5' WHERE used_by=4;
        UPDATE redeem_codes SET used_at='2025-01-01' WHERE used_by BETWEEN 6 AND 10;
        INSERT INTO api_keys(user_id,id,last_used_at,deleted_at) VALUES
            (6,51,'2025-08-16 22:15:36+08',now()),(6,52,NULL,NULL),(7,53,NULL,now()),(37,54,NULL,now()),(38,55,NULL,NULL);
        INSERT INTO usage_billing_dedup VALUES (51,'2025-08-16 22:15:48+08'),(54,now());
        INSERT INTO usage_billing_dedup_archive VALUES (53,'2025-08-17 01:23:45+08'),(55,now());
        INSERT INTO usage_dashboard_daily_users VALUES (6,'2025-08-16'),(8,'2025-08-17');
        INSERT INTO usage_dashboard_hourly_users VALUES (6,'2025-08-16 22:00:00+08'),(9,'2025-08-17 23:00:00+08');
        INSERT INTO redeem_codes(used_by,value,notes) VALUES (36,1,'抽奖活动: 新用户注册礼补偿');
        UPDATE users SET balance=0.00000001 WHERE id=21;
        UPDATE redeem_codes SET notes='trail' WHERE used_by=21;
        INSERT INTO usage_logs VALUES (21,now()-interval '360 hours'),(22,now()-interval '359 hours');
        INSERT INTO api_keys (user_id,last_used_at) VALUES (23,now());
        UPDATE redeem_codes SET used_at=now()-interval '359 hours' WHERE used_by=24;
        UPDATE users SET total_recharged=1 WHERE id=25;
        INSERT INTO payment_orders(user_id,status,paid_at) VALUES (1,'PENDING',NULL),(26,'COMPLETED',NULL),(27,'REFUNDED',now());
        INSERT INTO redeem_codes(used_by,value,notes,type) VALUES (28,1,'试用','balance'),(29,1,'微信充值','admin_balance'),
            (30,1,'抽奖活动: 其他','admin_balance'),(1,1,'抽奖活动: 其他','admin_balance');
        UPDATE users SET balance=2 WHERE id=1;
        UPDATE users SET balance=0 WHERE id=31;
        UPDATE users SET deleted_at=now() WHERE id=32;
        UPDATE users SET role='admin' WHERE id=33;
        INSERT INTO usage_dashboard_daily_users VALUES (34,current_date);
        INSERT INTO user_affiliate_ledger VALUES (35,'transfer');`)
	require.NoError(t, err)
	require.NoError(t, snapshotIdleTrials(ctx, client))
	for page, count := range []int{0, 20, 1, 0} {
		got, err := svc.GetIdleTrialBalances(ctx, page)
		require.NoError(t, err)
		require.Equal(t, "20.00000001", got.TotalBalance)
		require.EqualValues(t, 21, got.Total)
		require.Equal(t, 20, got.PageSize)
		require.Len(t, got.Items, count)
		for i, item := range got.Items {
			require.EqualValues(t, (page-1)*20+i+1, item.UserID)
		}
		if page == 1 {
			for i, precision := range []string{"second", "second", "day", "hour", "none"} {
				require.Equal(t, precision, got.Items[5+i].LastUsedPrecision)
			}
			require.Equal(t, "2025-08-16T14:15:48Z", got.Items[5].LastUsedAt.UTC().Format(time.RFC3339))
			require.Equal(t, "2025-08-16T17:23:45Z", got.Items[6].LastUsedAt.UTC().Format(time.RFC3339))
			require.Equal(t, "2025-08-16T16:00:00Z", got.Items[7].LastUsedAt.UTC().Format(time.RFC3339))
			require.Nil(t, got.Items[9].LastUsedAt)
		}
		if page == 2 {
			require.Equal(t, "0.00000001", got.Items[0].Balance)
		}
	}
	// Only the next daily batch should see these changes, but recovery rechecks them now.
	_, err = db.Exec(`UPDATE users SET frozen_balance=1 WHERE id=2;
        INSERT INTO payment_orders(user_id,status) VALUES (3,'PAID');
        UPDATE users SET balance=0.3 WHERE id=4;
        INSERT INTO api_keys(user_id,id) VALUES(5,56);
        INSERT INTO usage_billing_dedup VALUES(56,now());`)
	require.NoError(t, err)
	require.NoError(t, snapshotIdleTrials(ctx, client))
	got, err := svc.GetIdleTrialBalances(ctx, 0)
	require.NoError(t, err)
	require.Equal(t, "20.00000001", got.TotalBalance)
	require.Equal(t, "0.00000000", got.PoolBalance)
	require.Error(t, svc.RecoverIdleTrials(ctx, "2000-01-01", 2))
	compete := func(fn func() error) {
		t.Helper()
		results := make(chan error, 2)
		for i := 0; i < 2; i++ {
			go func() { results <- fn() }()
		}
		first, second := <-results, <-results
		if first != nil {
			first, second = second, first
		}
		require.NoError(t, first)
		require.Error(t, second)
	}
	day := got.Day
	compete(func() error { return svc.RecoverIdleTrials(ctx, day, 2) })
	got, err = svc.GetIdleTrialBalances(ctx, 1)
	require.NoError(t, err)
	require.NotNil(t, got.RecoveredAt)
	require.EqualValues(t, 17, got.RecoveredCount)
	require.Equal(t, "16.00000001", got.RecoveredAmount)
	require.Equal(t, got.RecoveredAmount, got.PoolBalance)
	require.True(t, got.Items[0].Recovered)
	require.False(t, got.Items[1].Recovered)
	check := func(query, want string) {
		t.Helper()
		var actual string
		require.NoError(t, db.QueryRow(query).Scan(&actual))
		require.Equal(t, want, actual)
	}
	check(`SELECT balance FROM users WHERE id=1`, "1.00000000")
	check(`SELECT balance FROM users WHERE id=4`, "0.30000000")
	check(`SELECT count(*) FROM redeem_codes WHERE value<0`, "17")
	check(`SELECT sum(value) FROM redeem_codes WHERE value<0`, "-16.00000001")
	usage := &UsageService{entClient: client}
	payout := EmberPayout{WinnerID: 1, ActivityID: 3, UserID: 2, Amount: "1.23"}
	require.NoError(t, usage.ApplyEmberPayout(ctx, payout))
	require.NoError(t, usage.ApplyEmberPayout(ctx, payout))
	payout.Amount = "1.24"
	require.ErrorIs(t, usage.ApplyEmberPayout(ctx, payout), ErrUsageEffectConflict)
	payout.WinnerID = 2
	payout.UserID = 999
	require.ErrorIs(t, usage.ApplyEmberPayout(ctx, payout), ErrUserNotFound)
	balance, err := usage.EmberPoolBalance(ctx)
	require.NoError(t, err)
	require.Equal(t, "14.77000001", balance)
	check(`SELECT balance FROM users WHERE id=2`, "2.23000000")
	check(`SELECT count(*) FROM ember_payouts`, "1")
	payout.UserID = 2
	payout.Amount = "10"
	results := make(chan error, 2)
	for id := int64(2); id <= 3; id++ {
		payout.WinnerID = id
		go func(p EmberPayout) { results <- usage.ApplyEmberPayout(ctx, p) }(payout)
	}
	a, b := <-results, <-results
	require.NotEqual(t, a == nil, b == nil)
	check(`SELECT balance FROM ember_pool`, "4.77000001")
	check(`SELECT count(*) FROM ember_payouts`, "2")
	check(`SELECT balance FROM users WHERE id=2`, "12.23000000")
	check(`SELECT count(*) FROM redeem_codes WHERE notes LIKE '抽奖活动: 余烬回响%'`, "2")
	// Account 4 was skipped because its balance changed, with no new usage or deposit.
	check(idleTrialSQL+` SELECT string_agg(id||'='||balance, ',') FROM eligible`, "4=0.30000000")
	// A later reward must not revive a previously recovered registration grant.
	_, err = db.Exec(`UPDATE users SET balance=1 WHERE id=6; INSERT INTO redeem_codes(used_by,value,notes) VALUES(6,1,'抽奖活动: 已发奖励')`)
	require.NoError(t, err)
	check(idleTrialSQL+` SELECT count(*) FROM eligible WHERE id=6`, "0")
}

func TestNextTrialSnapshot(t *testing.T) {
	before := time.Date(2026, 12, 13, 16, 9, 59, 0, time.UTC)
	boundary := before.Add(time.Second)
	require.True(t, nextTrialSnapshot(before).Equal(boundary))
	require.True(t, nextTrialSnapshot(boundary).Equal(boundary.Add(24*time.Hour)))
}
