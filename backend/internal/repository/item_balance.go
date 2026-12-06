package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *usageLogRepository) ApplyItemBalance(ctx context.Context, request *service.ItemBalanceRequest) error {
	if err := request.Validate(); err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,7216))`, request.EffectID); err != nil {
		return err
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return err
	}
	var matches bool
	err = tx.QueryRowContext(ctx, `SELECT payload=$1::jsonb FROM item_balance_settlements WHERE effect_id=$2`, payload, request.EffectID).Scan(&matches)
	if err == nil {
		if !matches {
			return service.ErrUsageEffectConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE users SET balance=balance+$1::numeric,updated_at=NOW() WHERE id=$2 AND deleted_at IS NULL`, request.Amount, request.UserID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return service.ErrUserNotFound
	}
	code, err := service.GenerateRedeemCode()
	if err != nil {
		return err
	}
	note := fmt.Sprintf("道具奖励 #%d：%s", request.ItemID, request.Note)
	if _, err = tx.ExecContext(ctx, `INSERT INTO redeem_codes(code,type,value,status,used_by,used_at,notes) VALUES($1,'admin_balance',$2::numeric,'used',$3,NOW(),$4)`, code, request.Amount, request.UserID, note); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO item_balance_settlements(effect_id,payload) VALUES($1,$2)`, request.EffectID, payload); err != nil {
		return err
	}
	return tx.Commit()
}
