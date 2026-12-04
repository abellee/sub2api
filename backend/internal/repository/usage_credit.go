package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/shopspring/decimal"
)

func (r *usageLogRepository) ApplyUsageCredit(ctx context.Context, request *service.UsageCreditRequest) (*service.UsageCreditResult, error) {
	if err := request.Validate(); err != nil {
		return nil, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	// Lock the request identity even when a differently named effect is replayed.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,7215))`, request.RequestID+":"+decimal.NewFromInt(request.APIKeyID).String()); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	result := &service.UsageCreditResult{}
	var matches bool
	err = tx.QueryRowContext(ctx, `SELECT payload=$1::jsonb,group_id,subscription_bill FROM usage_credit_settlements WHERE effect_id=$2 OR (user_id=$3 AND api_key_id=$4 AND request_id=$5)`, payload, request.EffectID, request.UserID, request.APIKeyID, request.RequestID).Scan(&matches, &result.GroupID, &result.SubscriptionBill)
	if err == nil {
		if !matches {
			return nil, service.ErrUsageEffectConflict
		}
		return result, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	var logID int64
	var actual string
	var billingType int
	var subID, groupID sql.NullInt64
	var chargedAt time.Time
	err = tx.QueryRowContext(ctx, `SELECT ul.id,ul.actual_cost::text,ul.billing_type,ul.subscription_id,ul.group_id,
 COALESCE((SELECT d.created_at FROM usage_billing_dedup d WHERE d.request_id=ul.request_id AND d.api_key_id=ul.api_key_id),
 (SELECT a.created_at FROM usage_billing_dedup_archive a WHERE a.request_id=ul.request_id AND a.api_key_id=ul.api_key_id),ul.created_at)
 FROM usage_logs ul WHERE ul.user_id=$1 AND ul.api_key_id=$2 AND ul.request_id=$3 FOR UPDATE OF ul`, request.UserID, request.APIKeyID, request.RequestID).Scan(&logID, &actual, &billingType, &subID, &groupID, &chargedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrUsageLogNotFound
	}
	if err != nil {
		return nil, err
	}
	before, err := decimal.NewFromString(actual)
	if err != nil {
		return nil, err
	}
	amount, _ := decimal.NewFromString(request.Amount)
	if !before.IsPositive() || amount.GreaterThan(before) {
		return nil, service.ErrUsageEffectConflict
	}
	after := before.Sub(amount)
	result.SubscriptionBill = billingType == int(service.BillingTypeSubscription)
	if groupID.Valid {
		result.GroupID = groupID.Int64
	}
	if result.SubscriptionBill {
		if !subID.Valid {
			return nil, service.ErrUsageEffectConflict
		}
		res, e := tx.ExecContext(ctx, `UPDATE user_subscriptions SET
 daily_usage_usd=CASE WHEN daily_window_start IS NULL OR daily_window_start<=$3 THEN GREATEST(0,daily_usage_usd-$1::numeric) ELSE daily_usage_usd END,
 weekly_usage_usd=CASE WHEN weekly_window_start IS NULL OR weekly_window_start<=$3 THEN GREATEST(0,weekly_usage_usd-$1::numeric) ELSE weekly_usage_usd END,
 monthly_usage_usd=CASE WHEN monthly_window_start IS NULL OR monthly_window_start<=$3 THEN GREATEST(0,monthly_usage_usd-$1::numeric) ELSE monthly_usage_usd END,
 updated_at=NOW() WHERE id=$2 AND user_id=$4`, amount.String(), subID.Int64, chargedAt, request.UserID)
		if e != nil {
			return nil, e
		}
		n, e := res.RowsAffected()
		if e != nil {
			return nil, e
		}
		if n != 1 {
			return nil, service.ErrSubscriptionNotFound
		}
	} else if billingType == int(service.BillingTypeBalance) {
		res, e := tx.ExecContext(ctx, `UPDATE users SET balance=balance+$1::numeric,updated_at=NOW() WHERE id=$2`, amount.String(), request.UserID)
		if e != nil {
			return nil, e
		}
		n, e := res.RowsAffected()
		if e != nil {
			return nil, e
		}
		if n != 1 {
			return nil, service.ErrUserNotFound
		}
	} else {
		return nil, service.ErrUsageEffectConflict
	}
	if _, err = tx.ExecContext(ctx, `UPDATE usage_logs SET actual_cost=$2::numeric WHERE id=$1`, logID, after.String()); err != nil {
		return nil, err
	}
	beforeText, afterText := before.String(), after.String()
	effect := service.UsageEffect{EffectID: request.EffectID, EventID: request.EventID, Kind: "cost", ItemID: request.ItemID, Value: "-$" + amount.String(), CostBefore: &beforeText, CostAfter: &afterText, RemainingCredit: &request.RemainingCredit}
	receipt, err := json.Marshal(effect)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO usage_log_effects(effect_id,usage_log_id,payload) VALUES($1,$2,$3)`, request.EffectID, logID, receipt); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO usage_credit_settlements(effect_id,user_id,api_key_id,request_id,payload,group_id,subscription_bill) VALUES($1,$2,$3,$4,$5,$6,$7)`, request.EffectID, request.UserID, request.APIKeyID, request.RequestID, payload, result.GroupID, result.SubscriptionBill); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO usage_credit_dirty_hours(bucket_start) SELECT date_trunc('hour',created_at) FROM usage_logs WHERE id=$1 ON CONFLICT(bucket_start) DO UPDATE SET bucket_start=EXCLUDED.bucket_start`, logID); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}
