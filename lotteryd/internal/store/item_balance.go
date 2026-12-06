package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"lotteryd/api/events"
	"lotteryd/internal/effects"
)

const itemBalanceSchemaSQL = `
CREATE TABLE IF NOT EXISTS item_balance_jobs (
 effect_id TEXT PRIMARY KEY,event_id TEXT NOT NULL,rule_id BIGINT NOT NULL,action_index INTEGER NOT NULL,
 payload JSONB NOT NULL,status TEXT NOT NULL DEFAULT 'pending',attempts INTEGER NOT NULL DEFAULT 0,
 last_error TEXT NOT NULL DEFAULT '',available_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),completed_at TIMESTAMPTZ,
 UNIQUE(event_id,rule_id,action_index)
);
CREATE INDEX IF NOT EXISTS item_balance_jobs_pending ON item_balance_jobs(available_at) WHERE status='pending';
`

func isBalanceRule(r EventRule) bool {
	return r.Action.Kind == "item_effect" && r.ResolvedAction != nil && r.ResolvedAction.Kind == "grant_balance"
}

// The stock change and durable job commit together; HTTP retries retain this identity.
func (s *Store) reserveItemBalance(ctx context.Context, tx *sql.Tx, e events.Event, r EventRule, uid int64, amount string) (int64, int64, error) {
	if !isBalanceRule(r) || effects.ValidateBalance(amount) != nil {
		return 0, 0, ErrInvalidEventRule
	}
	sum := sha256.Sum256([]byte(eventActionRef(e.ID, r)))
	request := effects.BalanceRequest{EffectID: "item-balance/" + hex.EncodeToString(sum[:]), EventID: e.ID, UserID: uid, ItemID: r.Action.ItemID, Amount: amount, Note: r.Name}
	payload, err := json.Marshal(request)
	if err != nil {
		return 0, 0, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO item_balance_jobs(effect_id,event_id,rule_id,action_index,payload) VALUES($1,$2,$3,$4,$5)`, request.EffectID, e.ID, r.ID, r.ActionIndex, payload)
	units, _ := effects.Units(amount)
	return units, r.Action.ItemID, err
}

func (s *Store) NextItemBalance(ctx context.Context) (*effects.BalanceRequest, error) {
	var raw []byte
	err := s.db.QueryRowContext(ctx, `UPDATE item_balance_jobs SET available_at=NOW()+INTERVAL '60 seconds',attempts=attempts+1 WHERE effect_id=(SELECT effect_id FROM item_balance_jobs WHERE status='pending' AND available_at<=NOW() ORDER BY available_at,created_at FOR UPDATE SKIP LOCKED LIMIT 1) RETURNING payload`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var request effects.BalanceRequest
	err = json.Unmarshal(raw, &request)
	return &request, err
}

func (s *Store) FinishItemBalance(ctx context.Context, id string, applyErr error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	status, reason := "applied", ""
	if applyErr != nil {
		status, reason = "pending", applyErr.Error()
		if len(reason) > 500 {
			reason = reason[:500]
		}
	}
	var eventID string
	var ruleID int64
	var actionIndex int
	err = tx.QueryRowContext(ctx, `UPDATE item_balance_jobs SET status=$2,last_error=$3,available_at=NOW()+LEAST(attempts,30)*INTERVAL '2 seconds',completed_at=CASE WHEN $2='applied' THEN NOW() ELSE NULL END WHERE effect_id=$1 AND status='pending' RETURNING event_id,rule_id,action_index`, id, status, reason).Scan(&eventID, &ruleID, &actionIndex)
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
