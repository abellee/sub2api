package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/shopspring/decimal"
)

// This endpoint records receipts only. Monetary effects must first settle through
// their dedicated transaction; a receipt cannot change balances or actual_cost.
func (r *usageLogRepository) RecordEffect(ctx context.Context, receipt *service.UsageEffectWrite) error {
	if err := receipt.Validate(); err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var id int64
	var actual string
	err = tx.QueryRowContext(ctx, `SELECT id, actual_cost::text FROM usage_logs WHERE user_id=$1 AND api_key_id=$2 AND request_id=$3 FOR UPDATE`, receipt.UserID, receipt.APIKeyID, receipt.RequestID).Scan(&id, &actual)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrUsageLogNotFound
	}
	if err != nil {
		return err
	}
	if receipt.Kind == "cost" {
		cost, err := decimal.NewFromString(actual)
		if err != nil {
			return err
		}
		after, _ := decimal.NewFromString(*receipt.CostAfter)
		if !cost.Equal(after) {
			return service.ErrUsageEffectConflict
		}
	}
	payload, err := json.Marshal(receipt.UsageEffect)
	if err != nil {
		return err
	}
	var key string
	err = tx.QueryRowContext(ctx, `INSERT INTO usage_log_effects(effect_id,usage_log_id,payload) VALUES($1,$2,$3::jsonb)
ON CONFLICT(effect_id) DO UPDATE SET effect_id=EXCLUDED.effect_id
WHERE usage_log_effects.usage_log_id=EXCLUDED.usage_log_id AND usage_log_effects.payload=EXCLUDED.payload
RETURNING effect_id`, receipt.EffectID, id, payload).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrUsageEffectConflict
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// One indexed lookup per nonempty page; never per row.
func (r *usageLogRepository) loadUsageLogEffects(ctx context.Context, logs []service.UsageLog) error {
	if len(logs) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(logs))
	positions := make(map[int64]int, len(logs))
	for i := range logs {
		ids = append(ids, logs[i].ID)
		positions[logs[i].ID] = i
	}
	rows, err := r.sql.QueryContext(ctx, `SELECT usage_log_id,payload FROM usage_log_effects WHERE usage_log_id=ANY($1::bigint[]) ORDER BY created_at,effect_id`, pq.Array(ids))
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return err
		}
		var effect service.UsageEffect
		if err := json.Unmarshal(raw, &effect); err != nil {
			return err
		}
		if index, ok := positions[id]; ok {
			logs[index].Effects = append(logs[index].Effects, effect)
		}
	}
	return rows.Err()
}
