package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"lotteryd/api/events"
	"lotteryd/internal/effects"
)

var errCreditNotSelected = errors.New("该笔消费已选择其他道具或道具数量不足")
var errCreditNotApplicable = errors.New("该事件没有可抵扣的已结算单笔消费")
var errCreditWindowLimited = errors.New("道具在限定时间内的抵扣额度已用完")

const usageCreditSchemaSQL = `
CREATE TABLE IF NOT EXISTS user_item_credit (
 user_id BIGINT NOT NULL, item_id BIGINT NOT NULL REFERENCES items(id),
 initial_units BIGINT NOT NULL CHECK(initial_units>0),
 remaining_units BIGINT NOT NULL CHECK(remaining_units>=0 AND remaining_units<=initial_units),
 config JSONB NOT NULL, PRIMARY KEY(user_id,item_id)
);
CREATE TABLE IF NOT EXISTS usage_credit_jobs (
 effect_id TEXT PRIMARY KEY, event_id TEXT NOT NULL, rule_id BIGINT NOT NULL,
 user_id BIGINT NOT NULL, api_key_id BIGINT NOT NULL, request_id TEXT NOT NULL,
 payload JSONB NOT NULL, status TEXT NOT NULL DEFAULT 'pending', attempts INTEGER NOT NULL DEFAULT 0,
 last_error TEXT NOT NULL DEFAULT '', available_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), completed_at TIMESTAMPTZ,
 UNIQUE(user_id,api_key_id,request_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS usage_credit_jobs_event_rule ON usage_credit_jobs(event_id,rule_id);
CREATE INDEX IF NOT EXISTS usage_credit_jobs_pending ON usage_credit_jobs(available_at) WHERE status='pending';
ALTER TABLE usage_credit_jobs ADD COLUMN IF NOT EXISTS action_index INTEGER NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS usage_credit_jobs_item_window ON usage_credit_jobs(user_id,((payload->>'item_id')::bigint),created_at);
`

func isCreditRule(r EventRule) bool {
	return r.Action.Kind == "item_effect" && (r.Action.EffectKind == "usage_credit" || r.ResolvedAction != nil && r.ResolvedAction.Kind == "usage_credit")
}
func hasCreditRules(rules []EventRule) bool {
	for _, r := range rules {
		if isCreditRule(r) {
			return true
		}
	}
	return false
}

// Expiring stock comes first; equal expiry retains the existing best-deduction preference.
func (s *Store) rankCreditRules(ctx context.Context, tx *sql.Tx, e events.Event, rules []EventRule) error {
	charge, _ := usageCreditCharge(e)
	type rank struct {
		expires time.Time
		cap     int64
	}
	ranks := map[[3]int64]rank{}
	for _, r := range rules {
		if !isCreditRule(r) {
			continue
		}
		stock, err := firstItemStock(ctx, tx, e.UserID, r.Action.ItemID, true, e.OccurredAt)
		if err != nil && !errors.Is(err, ErrInsufficientItem) {
			return err
		}
		value := rank{}
		if err == nil {
			var remaining int64
			var raw []byte
			err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT NULLIF(remaining_units,0) FROM user_item_credit WHERE user_id=$1 AND item_id=$2 AND batch_id=$3),$4::bigint),i.usage_scope FROM items i WHERE i.id=$2`, e.UserID, r.Action.ItemID, stock.BatchID, creditInitial(r)).Scan(&remaining, &raw)
			if err != nil {
				return err
			}
			value.cap = min(remaining, charge)
			var scope effects.ItemUsageScope
			if err = json.Unmarshal(raw, &scope); err != nil {
				return err
			}
			for _, limit := range scope.EffectiveDeductionLimits() {
				budget, err := creditWindowRemaining(ctx, tx, e.UserID, r.Action.ItemID, limit)
				if err != nil {
					return err
				}
				value.cap = min(value.cap, budget)
			}
			if stock.ExpiresAt.Valid {
				value.expires = stock.ExpiresAt.Time
			}
		}
		ranks[[3]int64{r.ID, int64(r.ActionIndex), r.Action.ItemID}] = value
	}
	sort.SliceStable(rules, func(i, j int) bool {
		if isCreditRule(rules[i]) && isCreditRule(rules[j]) {
			a, b := ranks[[3]int64{rules[i].ID, int64(rules[i].ActionIndex), rules[i].Action.ItemID}], ranks[[3]int64{rules[j].ID, int64(rules[j].ActionIndex), rules[j].Action.ItemID}]
			if (a.cap > 0) != (b.cap > 0) {
				return a.cap > 0
			}
			if !a.expires.Equal(b.expires) {
				if a.expires.IsZero() {
					return false
				}
				if b.expires.IsZero() {
					return true
				}
				return a.expires.Before(b.expires)
			}
			return a.cap > b.cap
		}
		return isCreditRule(rules[i]) && !isCreditRule(rules[j])
	})
	return nil
}

// A simple-mode event can report a calculated price while charging no money.
func usageCreditCharge(e events.Event) (int64, error) {
	charge, err := effects.Units(e.Data["actual_cost"])
	if err != nil {
		return 0, err
	}
	if raw, ok := e.Data["usage_credit_cost"]; ok {
		charged, err := effects.Units(raw)
		if err != nil {
			return 0, err
		}
		charge = min(charge, charged)
	}
	return charge, nil
}
func creditInitial(r EventRule) int64 { n, _ := effects.Units(r.ResolvedAction.Credit); return n }

// Reservations, including retries waiting for settlement, count toward the rolling limit.
func creditWindowRemaining(ctx context.Context, tx *sql.Tx, uid, itemID int64, limit effects.ItemDeductionLimit) (int64, error) {
	if err := limit.Validate(); err != nil {
		return 0, err
	}
	maximum, _ := effects.Units(limit.Amount)
	var remaining int64
	err := tx.QueryRowContext(ctx, `SELECT GREATEST(0,$4::numeric-COALESCE(SUM((payload->>'amount')::numeric*100000000),0))::bigint FROM usage_credit_jobs WHERE user_id=$1 AND (payload->>'item_id')::bigint=$2 AND created_at>statement_timestamp()-$3::bigint*INTERVAL '1 second'`, uid, itemID, int64(limit.Window()/time.Second), maximum).Scan(&remaining)
	return remaining, err
}

func (s *Store) reserveUsageCredit(ctx context.Context, tx *sql.Tx, e events.Event, r EventRule, uid int64, limits []effects.ItemDeductionLimit) (int64, int64, error) {
	if r.Recipient != "user" || uid != e.UserID || r.Action.Quantity != 1 || !r.Action.ConsumeItem {
		return 0, 0, errors.New("抵扣仅支持当前用户的单笔扣费")
	}
	// Eligibility depends on the supplied charge, never the event name.
	if e.Data["billing_settled"] != "true" || e.Data["usage_credit_cost"] == "" {
		return 0, 0, errCreditNotApplicable
	}
	charge, err := usageCreditCharge(e)
	keyID, _ := strconv.ParseInt(e.Data["api_key_id"], 10, 64)
	requestID := e.Data["source_id"]
	if err != nil || charge <= 0 || keyID <= 0 || requestID == "" || len(requestID) > 200 || len(e.ID) > 200 {
		return 0, 0, errCreditNotApplicable
	}
	var exists bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM usage_credit_jobs WHERE user_id=$1 AND api_key_id=$2 AND request_id=$3)`, uid, keyID, requestID).Scan(&exists); err != nil {
		return 0, 0, err
	}
	if exists {
		return 0, 0, errCreditNotSelected
	}
	if err = lockItemStock(ctx, tx, uid, r.Action.ItemID); err != nil {
		return 0, 0, err
	}
	stock, err := firstItemStock(ctx, tx, uid, r.Action.ItemID, true, e.OccurredAt)
	if errors.Is(err, ErrInsufficientItem) {
		return 0, 0, errCreditNotSelected
	}
	if err != nil {
		return 0, 0, err
	}
	budget := charge
	for _, limit := range limits {
		windowBudget, err := creditWindowRemaining(ctx, tx, uid, r.Action.ItemID, limit)
		if err != nil {
			return 0, 0, err
		}
		budget = min(budget, windowBudget)
		if budget == 0 {
			return 0, 0, errCreditWindowLimited
		}
	}
	cfg := r.ResolvedAction.CreditConfig
	if err = cfg.Validate(); err != nil {
		return 0, 0, err
	}
	initial := creditInitial(r)
	raw, _ := json.Marshal(cfg)
	_, err = tx.ExecContext(ctx, `INSERT INTO user_item_credit(user_id,item_id,initial_units,remaining_units,config,batch_id) VALUES($1,$2,$3,$3,$4,$5) ON CONFLICT DO NOTHING`, uid, r.Action.ItemID, initial, raw, stock.BatchID)
	if err != nil {
		return 0, 0, err
	}
	var remaining int64
	if err = tx.QueryRowContext(ctx, `SELECT initial_units,remaining_units,config FROM user_item_credit WHERE user_id=$1 AND item_id=$2 AND batch_id=$3 FOR UPDATE`, uid, r.Action.ItemID, stock.BatchID).Scan(&initial, &remaining, &raw); err != nil {
		return 0, 0, err
	}
	if err = json.Unmarshal(raw, &cfg); err != nil {
		return 0, 0, err
	}
	amount, err := effects.Deduct(cfg, initial, remaining, charge)
	if err != nil {
		return 0, 0, err
	}
	// Cap the result without changing the original random deduction range.
	amount = min(amount, budget)
	remaining -= amount
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d/%d/%s", uid, keyID, requestID)))
	request := effects.CreditRequest{EffectID: "usage-credit/" + hex.EncodeToString(sum[:]), EventID: e.ID, UserID: uid, APIKeyID: keyID, RequestID: requestID, ItemID: r.Action.ItemID, Amount: effects.Money(amount), RemainingCredit: effects.Money(remaining)}
	payload, _ := json.Marshal(request)
	_, err = tx.ExecContext(ctx, `INSERT INTO usage_credit_jobs(effect_id,event_id,rule_id,user_id,api_key_id,request_id,payload,action_index,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,clock_timestamp())`, request.EffectID, e.ID, r.ID, uid, keyID, requestID, payload, r.ActionIndex)
	if err != nil {
		return 0, 0, err
	}
	consumed := 0
	if remaining == 0 {
		consumed = 1
		if _, err = tx.ExecContext(ctx, `DELETE FROM user_item_credit WHERE user_id=$1 AND item_id=$2 AND batch_id=$3`, uid, r.Action.ItemID, stock.BatchID); err != nil {
			return 0, 0, err
		}
	} else {
		if _, err = tx.ExecContext(ctx, `UPDATE user_item_credit SET remaining_units=$3 WHERE user_id=$1 AND item_id=$2 AND batch_id=$4`, uid, r.Action.ItemID, remaining, stock.BatchID); err != nil {
			return 0, 0, err
		}
	}
	if err = deductItemBatch(ctx, tx, uid, r.Action.ItemID, stock.BatchID, consumed, true); err != nil {
		return 0, 0, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO item_usage_records(user_id,item_id,quantity,ref_type,ref_id,note,ext_json,created_at) VALUES($1,$2,$3,'usage_credit',$4,$5,$6,$7)`, uid, r.Action.ItemID, consumed, request.EffectID, r.Name, string(payload), fmtTime(time.Now()))
	return amount, r.Action.ItemID, err
}

// Lease without holding a database connection during the HTTP call. Replays use the same effect ID.
func (s *Store) NextUsageCredit(ctx context.Context) (*effects.CreditRequest, error) {
	var raw []byte
	err := s.db.QueryRowContext(ctx, `UPDATE usage_credit_jobs SET available_at=NOW()+INTERVAL '60 seconds',attempts=attempts+1 WHERE effect_id=(SELECT effect_id FROM usage_credit_jobs WHERE status='pending' AND available_at<=NOW() ORDER BY available_at,created_at FOR UPDATE SKIP LOCKED LIMIT 1) RETURNING payload`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var request effects.CreditRequest
	err = json.Unmarshal(raw, &request)
	return &request, err
}
func (s *Store) FinishUsageCredit(ctx context.Context, id string, applyErr error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	status, reason := "applied", ""
	if applyErr != nil {
		status = "pending"
		reason = applyErr.Error()
		if len(reason) > 500 {
			reason = reason[:500]
		}
	}
	var eventID string
	var ruleID int64
	var actionIndex int
	err = tx.QueryRowContext(ctx, `UPDATE usage_credit_jobs SET status=$2,last_error=$3,available_at=NOW()+LEAST(attempts,30)*INTERVAL '2 seconds',completed_at=CASE WHEN $2='applied' THEN NOW() ELSE NULL END WHERE effect_id=$1 AND status='pending' RETURNING event_id,rule_id,action_index`, id, status, reason).Scan(&eventID, &ruleID, &actionIndex)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE gameplay_executions SET status=$3,reason=$4 WHERE event_id=$1 AND rule_id=$2 AND action_index=$5`, eventID, ruleID, status, reason, actionIndex); err != nil {
		return err
	}
	if applyErr == nil {
		if _, err = tx.ExecContext(ctx, `UPDATE item_effect_receipts SET completed_at=COALESCE(completed_at,clock_timestamp()) WHERE id=$1`, eventActionRef(eventID, EventRule{ID: ruleID, ActionIndex: actionIndex})); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if applyErr == nil {
		s.notifyItemEffects()
	}
	return nil
}
