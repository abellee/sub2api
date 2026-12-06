package repository

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestItemBalanceAtomicConcurrentReplayConflictAndHistory(t *testing.T) {
	db := creditPostgres(t)
	_, err := db.Exec(`ALTER TABLE users ADD COLUMN deleted_at TIMESTAMPTZ;
CREATE TABLE redeem_codes(code TEXT UNIQUE,type TEXT,value NUMERIC(20,8),status TEXT,used_by BIGINT,used_at TIMESTAMPTZ,notes TEXT);`)
	require.NoError(t, err)
	migration, err := os.ReadFile("../../migrations/286_item_balance_settlements.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(migration))
	require.NoError(t, err)
	repo := &usageLogRepository{db: db, sql: db}
	ctx := context.Background()
	r := &service.ItemBalanceRequest{EffectID: "item-balance/one", EventID: "event", UserID: 2, ItemID: 7, Amount: "0.12345678", Note: "reward"}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- repo.ApplyItemBalance(ctx, r) }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	var balance, value, note string
	var count int
	require.NoError(t, db.QueryRow(`SELECT balance::text FROM users WHERE id=2`).Scan(&balance))
	require.Equal(t, "10.12345678", balance)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM redeem_codes`).Scan(&count))
	require.Equal(t, 1, count)
	require.NoError(t, db.QueryRow(`SELECT value::text,notes FROM redeem_codes WHERE used_by=2 AND type='admin_balance' AND status='used'`).Scan(&value, &note))
	require.Equal(t, "0.12345678", value)
	require.Contains(t, note, "#7")
	wrong := *r
	wrong.Amount = "2"
	require.ErrorIs(t, repo.ApplyItemBalance(ctx, &wrong), service.ErrUsageEffectConflict)
	wrong.EffectID = "item-balance/missing-user"
	wrong.UserID = 99999
	require.ErrorIs(t, repo.ApplyItemBalance(ctx, &wrong), service.ErrUserNotFound)
	// A history write failure must roll back the wallet and receipt too.
	_, err = db.Exec(`ALTER TABLE redeem_codes ADD CONSTRAINT reject_reward CHECK(value<1)`)
	require.NoError(t, err)
	wrong.UserID = 2
	wrong.EffectID = "item-balance/rollback"
	require.Error(t, repo.ApplyItemBalance(ctx, &wrong))
	require.NoError(t, db.QueryRow(`SELECT balance::text FROM users WHERE id=2`).Scan(&balance))
	require.Equal(t, "10.12345678", balance)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM item_balance_settlements`).Scan(&count))
	require.Equal(t, 1, count)
}
