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
`

func isCreditRule(r EventRule) bool {
	return r.Action.Kind == "item_effect" && r.ResolvedAction != nil && r.ResolvedAction.Kind == "usage_credit"
}
func hasCreditRules(rules []EventRule) bool {
	for _, r := range rules {
		if isCreditRule(r) {
			return true
		}
	}
	return false
}

// Rank by available cap; conditions, probability and limits are still evaluated by applyEventRule.
func (s *Store) rankCreditRules(ctx context.Context, tx *sql.Tx, e events.Event, rules []EventRule) error {
	charge, _ := usageCreditCharge(e)
	caps := map[[2]int64]int64{}
	for _, r := range rules {
		if !isCreditRule(r) {
			continue
		}
		var remaining int64
		err := tx.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(c.remaining_units,0),$3::bigint) FROM user_items u JOIN items i ON i.id=u.item_id LEFT JOIN user_item_credit c ON c.user_id=u.user_id AND c.item_id=u.item_id WHERE u.user_id=$1 AND u.item_id=$2 AND u.quantity>0 AND i.status='active'`, e.UserID, r.Action.ItemID, creditInitial(r)).Scan(&remaining)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		caps[[2]int64{r.ID, int64(r.ActionIndex)}] = min(remaining, charge)
	}
	sort.SliceStable(rules, func(i, j int) bool {
		if isCreditRule(rules[i]) && isCreditRule(rules[j]) {
			return caps[[2]int64{rules[i].ID, int64(rules[i].ActionIndex)}] > caps[[2]int64{rules[j].ID, int64(rules[j].ActionIndex)}]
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

func (s *Store) reserveUsageCredit(ctx context.Context, tx *sql.Tx, e events.Event, r EventRule, uid int64) (int64, int64, error) {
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
	var quantity int
	if err = tx.QueryRowContext(ctx, `SELECT quantity FROM user_items WHERE user_id=$1 AND item_id=$2 FOR UPDATE`, uid, r.Action.ItemID).Scan(&quantity); err != nil {
		return 0, 0, err
	}
	if quantity <= 0 {
		return 0, 0, errCreditNotSelected
	}
	cfg := r.ResolvedAction.CreditConfig
	if err = cfg.Validate(); err != nil {
		return 0, 0, err
	}
	initial := creditInitial(r)
	raw, _ := json.Marshal(cfg)
	_, err = tx.ExecContext(ctx, `INSERT INTO user_item_credit(user_id,item_id,initial_units,remaining_units,config) VALUES($1,$2,$3,$3,$4) ON CONFLICT DO NOTHING`, uid, r.Action.ItemID, initial, raw)
	if err != nil {
		return 0, 0, err
	}
	var remaining int64
	if err = tx.QueryRowContext(ctx, `SELECT initial_units,remaining_units,config FROM user_item_credit WHERE user_id=$1 AND item_id=$2 FOR UPDATE`, uid, r.Action.ItemID).Scan(&initial, &remaining, &raw); err != nil {
		return 0, 0, err
	}
	if err = json.Unmarshal(raw, &cfg); err != nil {
		return 0, 0, err
	}
	amount, err := effects.Deduct(cfg, initial, remaining, charge)
	if err != nil {
		return 0, 0, err
	}
	remaining -= amount
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d/%d/%s", uid, keyID, requestID)))
	request := effects.CreditRequest{EffectID: "usage-credit/" + hex.EncodeToString(sum[:]), EventID: e.ID, UserID: uid, APIKeyID: keyID, RequestID: requestID, ItemID: r.Action.ItemID, Amount: effects.Money(amount), RemainingCredit: effects.Money(remaining)}
	payload, _ := json.Marshal(request)
	_, err = tx.ExecContext(ctx, `INSERT INTO usage_credit_jobs(effect_id,event_id,rule_id,user_id,api_key_id,request_id,payload,action_index) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, request.EffectID, e.ID, r.ID, uid, keyID, requestID, payload, r.ActionIndex)
	if err != nil {
		return 0, 0, err
	}
	consumed := 0
	if remaining == 0 {
		consumed = 1
		if _, err = tx.ExecContext(ctx, `DELETE FROM user_item_credit WHERE user_id=$1 AND item_id=$2`, uid, r.Action.ItemID); err != nil {
			return 0, 0, err
		}
	} else {
		if _, err = tx.ExecContext(ctx, `UPDATE user_item_credit SET remaining_units=$3 WHERE user_id=$1 AND item_id=$2`, uid, r.Action.ItemID, remaining); err != nil {
			return 0, 0, err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE user_items SET quantity=quantity-$3,updated_at=$4 WHERE user_id=$1 AND item_id=$2`, uid, r.Action.ItemID, consumed, fmtTime(time.Now())); err != nil {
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
	return tx.Commit()
}
