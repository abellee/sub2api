package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"time"

	"lotteryd/internal/effects"
)

const itemEffectSchemaSQL = `
CREATE TABLE IF NOT EXISTS item_effect_receipts (
 id TEXT PRIMARY KEY,user_id BIGINT NOT NULL,payload JSONB NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),completed_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS item_effect_receipts_user ON item_effect_receipts(user_id,completed_at);
`

type ItemEffectReceipt struct {
	ID             string    `json:"id"`
	UserID         int64     `json:"user_id"`
	ItemID         int64     `json:"item_id"`
	Name           string    `json:"name"`
	Kind           string    `json:"kind"`
	Value          string    `json:"value"`
	CoverAsset     string    `json:"cover_asset"`
	AnimationAsset string    `json:"animation_asset"`
	Target         string    `json:"target"`
	CompletedAt    time.Time `json:"completed_at"`
}

func validItemAnimationTarget(target string) bool {
	switch target {
	case "", "auto", "balance", "points_overview", "points_sidebar", "items_overview", "items_sidebar", "center":
		return true
	}
	return false
}

func recordItemEffect(ctx context.Context, tx *sql.Tx, eventID string, r EventRule, uid int64, status string, amount int64) error {
	if r.ResolvedAction == nil {
		return nil
	}
	receipt := ItemEffectReceipt{ID: eventActionRef(eventID, r), UserID: uid, ItemID: r.Action.ItemID, Kind: r.ResolvedAction.Kind, Value: strconv.FormatInt(amount, 10)}
	if receipt.Kind == "grant_balance" || receipt.Kind == "usage_credit" {
		receipt.Value = effects.Money(amount)
	}
	if err := tx.QueryRowContext(ctx, `SELECT name,cover_asset,use_animation_asset,animation_target FROM items WHERE id=$1`, receipt.ItemID).Scan(&receipt.Name, &receipt.CoverAsset, &receipt.AnimationAsset, &receipt.Target); err != nil {
		return err
	}
	// Existing items remain quiet until a use animation is configured.
	if receipt.AnimationAsset == "" {
		return nil
	}
	payload, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO item_effect_receipts(id,user_id,payload,completed_at) VALUES($1,$2,$3,CASE WHEN $4='applied' THEN clock_timestamp() ELSE NULL END) ON CONFLICT DO NOTHING`, receipt.ID, uid, payload, status)
	return err
}

func (s *Store) RecentItemEffects(ctx context.Context, uid int64) ([]ItemEffectReceipt, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT payload,completed_at FROM item_effect_receipts WHERE user_id=$1 AND completed_at>=NOW()-INTERVAL '15 minutes' ORDER BY completed_at,id`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ItemEffectReceipt{}
	for rows.Next() {
		var raw []byte
		var at time.Time
		if err = rows.Scan(&raw, &at); err != nil {
			return nil, err
		}
		var receipt ItemEffectReceipt
		if err = json.Unmarshal(raw, &receipt); err != nil {
			return nil, err
		}
		receipt.CompletedAt = at
		out = append(out, receipt)
	}
	return out, rows.Err()
}

func (s *Store) ItemEffectChanges() <-chan struct{} { return s.itemEffectChanges }
func (s *Store) notifyItemEffects() {
	select {
	case s.itemEffectChanges <- struct{}{}:
	default:
	}
}
