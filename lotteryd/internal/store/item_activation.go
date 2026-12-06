package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"lotteryd/api/events"
	"lotteryd/internal/effects"
	"time"
)

var errItemNotActivated = errors.New("主动道具尚未启用")

const itemActivationSchemaSQL = `
CREATE TABLE IF NOT EXISTS user_item_activations (
 user_id BIGINT NOT NULL,item_id BIGINT NOT NULL REFERENCES items(id),batch_id BIGINT NOT NULL,
 activated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),PRIMARY KEY(user_id,item_id,batch_id)
);
CREATE TABLE IF NOT EXISTS item_activation_requests (
 user_id BIGINT NOT NULL,request_id TEXT NOT NULL,item_id BIGINT NOT NULL REFERENCES items(id),batch_id BIGINT NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),PRIMARY KEY(user_id,request_id)
);
`

type InventoryActivation struct {
	RequestID string `json:"request_id"`
	ItemID    int64  `json:"item_id"`
	BatchID   int64  `json:"batch_id"`
}

// Event-driven items enable one unit; other active items apply one unit immediately.
func (s *Store) ActivateInventory(ctx context.Context, uid int64, c InventoryActivation) (bool, error) {
	if uid <= 0 || c.ItemID <= 0 || c.BatchID < 0 || len(c.RequestID) != 36 {
		return false, ErrInvalidShopData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(7214,hashtext($1::bigint::text))`, uid); err != nil {
		return false, err
	}
	var previousItem, previousBatch int64
	err = tx.QueryRowContext(ctx, `SELECT item_id,batch_id FROM item_activation_requests WHERE user_id=$1 AND request_id=$2`, uid, c.RequestID).Scan(&previousItem, &previousBatch)
	if err == nil {
		if previousItem != c.ItemID || previousBatch != c.BatchID {
			return false, ErrInventoryConflict
		}
		return false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	var mode, status, kind, name, params string
	var requiresEvent bool
	var raw []byte
	if err = tx.QueryRowContext(ctx, `SELECT use_mode,status,kind,usage_scope,name,params_json,requires_event FROM items WHERE id=$1 FOR SHARE`, c.ItemID).Scan(&mode, &status, &kind, &raw, &name, &params, &requiresEvent); err != nil {
		return false, err
	}
	if mode != "active" || status != "active" {
		return false, fmt.Errorf("%w: 道具当前无法启用", ErrInvalidShopData)
	}
	if kind != "usage_credit" && kind != "grant_points" && kind != "grant_item" && kind != "grant_balance" {
		return false, fmt.Errorf("%w: 道具尚未绑定可用效果", ErrInvalidShopData)
	}
	var scope effects.ItemUsageScope
	if err = json.Unmarshal(raw, &scope); err != nil {
		return false, err
	}
	if scope.TimeWindow != nil && !scope.TimeWindow.Matches(time.Now()) {
		return false, fmt.Errorf("%w: 当前不在道具起效时段", ErrInvalidShopData)
	}
	if err = lockItemStock(ctx, tx, uid, c.ItemID); err != nil {
		return false, err
	}
	var quantity int
	if err = tx.QueryRowContext(ctx, availableItemStockSQL+`SELECT quantity FROM available WHERE batch_id=$3 AND quantity>0`, uid, c.ItemID, c.BatchID).Scan(&quantity); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrInsufficientItem
		}
		return false, err
	}
	var n int64
	if !requiresEvent {
		if kind == "usage_credit" {
			return false, ErrInvalidShopData
		}
		var action EventAction
		if err = json.Unmarshal([]byte(params), &action); err != nil {
			return false, err
		}
		action.Kind = kind
		validation := EventRule{Name: name, EventType: "billing.completed", Recipient: "user", Action: action}
		if validation.Validate() != nil {
			return false, ErrInvalidShopData
		}
		if err = deductItemBatch(ctx, tx, uid, c.ItemID, c.BatchID, 1, true); err != nil {
			return false, err
		}
		e := events.Event{ID: fmt.Sprintf("item-use/%d/%s", uid, c.RequestID), Type: "item.use", Source: "lotteryd", UserID: uid, OccurredAt: time.Now().UTC()}
		r := EventRule{Name: name, Action: EventAction{Kind: "item_effect", ItemID: c.ItemID, Quantity: 1, ConsumeItem: true}, ResolvedAction: &action}
		amount, _, applyErr := s.applyRewardAction(ctx, tx, e, r, uid, action)
		if applyErr != nil {
			return false, applyErr
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO item_usage_records(user_id,item_id,quantity,ref_type,ref_id,note,ext_json,created_at) VALUES($1,$2,1,'item_use',$3,$4,'{}',$5)`, uid, c.ItemID, eventActionRef(e.ID, r), name, fmtTime(time.Now())); err != nil {
			return false, err
		}
		status := "applied"
		if kind == "grant_balance" {
			status = "pending"
		}
		if err = recordItemEffect(ctx, tx, e.ID, r, uid, status, amount); err != nil {
			return false, err
		}
		n = 1
	} else {
		res, insertErr := tx.ExecContext(ctx, `INSERT INTO user_item_activations(user_id,item_id,batch_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, uid, c.ItemID, c.BatchID)
		if insertErr != nil {
			return false, insertErr
		}
		n, err = res.RowsAffected()
	}
	if err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO item_activation_requests(user_id,request_id,item_id,batch_id) VALUES($1,$2,$3,$4)`, uid, c.RequestID, c.ItemID, c.BatchID); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	if !requiresEvent {
		s.notifyItemEffects()
		if kind == "grant_item" {
			s.notifyItemGrants()
		}
	}
	return n > 0, nil
}
