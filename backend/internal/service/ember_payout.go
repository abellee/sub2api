package service

import (
	"context"
	"database/sql"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

type EmberPayout struct {
	WinnerID   int64  `json:"winner_id"`
	ActivityID int64  `json:"activity_id"`
	UserID     int64  `json:"user_id"`
	Amount     string `json:"amount"`
}

func (s *UsageService) EmberPoolBalance(ctx context.Context) (string, error) {
	rows, err := s.entClient.QueryContext(ctx, `SELECT balance::text FROM ember_pool WHERE id=1`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return "", err
		}
		return "", sql.ErrNoRows
	}
	var balance string
	err = rows.Scan(&balance)
	return balance, err
}

// 中奖记录的 ID 是幂等键。扣池、到账、余额流水和回执必须同时提交。
func (s *UsageService) ApplyEmberPayout(ctx context.Context, r EmberPayout) error {
	if r.WinnerID <= 0 || r.ActivityID <= 0 || r.UserID <= 0 || !usageEffectAmount.MatchString(r.Amount) {
		return ErrUsageEffectInvalid
	}
	amount, _ := decimal.NewFromString(r.Amount)
	if !amount.IsPositive() {
		return ErrUsageEffectInvalid
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	inserted, err := tx.ExecContext(ctx, `INSERT INTO ember_payouts(winner_id,activity_id,user_id,amount) VALUES($1,$2,$3,$4)
        ON CONFLICT(winner_id) DO NOTHING`, r.WinnerID, r.ActivityID, r.UserID, r.Amount)
	if err != nil {
		return err
	}
	n, err := inserted.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		rows, err := tx.QueryContext(ctx, `SELECT 1 FROM ember_payouts WHERE winner_id=$1 AND activity_id=$2 AND user_id=$3 AND amount=$4`, r.WinnerID, r.ActivityID, r.UserID, r.Amount)
		if err != nil {
			return err
		}
		exists := rows.Next()
		rows.Close()
		if err = rows.Err(); err != nil {
			return err
		}
		if !exists {
			return ErrUsageEffectConflict
		}
	} else {
		debit, err := tx.ExecContext(ctx, `UPDATE ember_pool SET balance=balance-$1::numeric WHERE id=1 AND balance>=$1::numeric`, r.Amount)
		if err != nil {
			return err
		}
		if n, err := debit.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return infraerrors.Conflict("EMBER_POOL_INSUFFICIENT", "余烬奖池余额不足")
		}
		code, err := GenerateRedeemCode()
		if err != nil {
			return err
		}
		credit, err := tx.ExecContext(ctx, `WITH credited AS (
               UPDATE users SET balance=balance+$1::numeric,updated_at=now() WHERE id=$2 AND deleted_at IS NULL RETURNING id
            ) INSERT INTO redeem_codes(code,type,value,status,used_by,used_at,notes)
              SELECT $3,'admin_balance',$1::numeric,'used',id,now(),'抽奖活动: 余烬回响 # ' || $4::text FROM credited`, r.Amount, r.UserID, code, r.ActivityID)
		if err != nil {
			return err
		}
		if n, err := credit.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrUserNotFound
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	cacheCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	s.invalidateUsageCaches(cacheCtx, r.UserID, true)
	if s.billingCache != nil {
		return s.billingCache.InvalidateUserBalance(cacheCtx, r.UserID)
	}
	return nil
}
