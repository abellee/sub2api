package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"lotteryd/api/events"
	"lotteryd/internal/effects"
)

const inventorySchemaSQL = `
CREATE TABLE IF NOT EXISTS inventory_admin_changes (
 request_id TEXT PRIMARY KEY, admin_id BIGINT NOT NULL, user_id BIGINT NOT NULL,
 item_id BIGINT NOT NULL, operation TEXT NOT NULL, quantity INTEGER NOT NULL,
 quantity_after INTEGER NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS inventory_admin_changes_user ON inventory_admin_changes(user_id,created_at DESC);
CREATE INDEX IF NOT EXISTS item_usage_inventory ON item_usage_records(user_id,item_id) INCLUDE(quantity) WHERE quantity>0;
CREATE TABLE IF NOT EXISTS inventory_discards (
 user_id BIGINT NOT NULL, request_id TEXT NOT NULL, item_id BIGINT NOT NULL REFERENCES items(id),
 quantity BIGINT NOT NULL CHECK(quantity>0), created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 PRIMARY KEY(user_id,request_id)
);
CREATE INDEX IF NOT EXISTS inventory_discards_items ON inventory_discards(user_id,item_id) INCLUDE(quantity);
`

// Consumed units remain visible separately from usable stock, including historical consumption.
const inventoryStockSQL = `WITH stock AS (
 SELECT item_id,quantity::bigint AS quantity,false AS expired FROM user_items WHERE user_id=$1 AND quantity>0
 UNION ALL
 SELECT used.item_id,used.quantity-COALESCE(d.quantity,0),true
 FROM (SELECT item_id,SUM(quantity) AS quantity FROM item_usage_records WHERE user_id=$1 AND quantity>0 GROUP BY item_id) used
 LEFT JOIN (SELECT item_id,SUM(quantity) AS quantity FROM inventory_discards WHERE user_id=$1 GROUP BY item_id) d ON d.item_id=used.item_id
 WHERE used.quantity>COALESCE(d.quantity,0)
) `

var ErrInventoryConflict = errors.New("inventory change conflicts with an existing request")

type InventoryItem struct {
	ID                    int64   `json:"id"`
	Name                  string  `json:"name"`
	Description           string  `json:"description"`
	CoverAsset            string  `json:"cover_asset"`
	ActiveAsset           string  `json:"active_asset"`
	ExpiredAsset          string  `json:"expired_asset"`
	AnimationAsset        string  `json:"animation_asset"`
	GeneralAnimationAsset string  `json:"general_animation_asset"`
	Expired               bool    `json:"expired"`
	Status                string  `json:"status"`
	Quantity              int     `json:"quantity"`
	RemainingCredit       *string `json:"remaining_credit,omitempty"`
	InitialCredit         *string `json:"initial_credit,omitempty"`
}
type InventoryPage struct {
	Items         []InventoryItem `json:"items"`
	Total         int64           `json:"total"`
	TotalQuantity int64           `json:"total_quantity"`
	Page          int             `json:"page"`
	PageSize      int             `json:"page_size"`
}

func (s *Store) Inventory(ctx context.Context, userID int64, page, size int) (InventoryPage, error) {
	out := InventoryPage{Items: []InventoryItem{}, Page: page, PageSize: size}
	if userID <= 0 || page < 1 || page > 1000000 || size < 1 || size > 50 {
		return out, ErrInvalidShopData
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, inventoryStockSQL+`SELECT COUNT(*),COALESCE(SUM(quantity) FILTER(WHERE NOT expired),0) FROM stock JOIN items i ON i.id=stock.item_id`, userID).Scan(&out.Total, &out.TotalQuantity)
	if err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, inventoryStockSQL+`SELECT i.id,i.name,i.description,i.cover_asset,i.active_asset,i.expired_asset,i.animation_asset,i.general_animation_asset,i.status,u.quantity,u.expired,i.kind,i.params_json,c.initial_units,c.remaining_units FROM stock u JOIN items i ON i.id=u.item_id LEFT JOIN user_item_credit c ON c.user_id=$1 AND c.item_id=u.item_id AND NOT u.expired ORDER BY i.id DESC,u.expired LIMIT $2 OFFSET $3`, userID, size, (page-1)*size)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var it InventoryItem
		var kind, params string
		var initial, remaining sql.NullInt64
		if err = rows.Scan(&it.ID, &it.Name, &it.Description, &it.CoverAsset, &it.ActiveAsset, &it.ExpiredAsset, &it.AnimationAsset, &it.GeneralAnimationAsset, &it.Status, &it.Quantity, &it.Expired, &kind, &params, &initial, &remaining); err != nil {
			rows.Close()
			return out, err
		}
		if kind == "usage_credit" {
			if initial.Valid && remaining.Valid {
				a, b := effects.Money(initial.Int64), effects.Money(remaining.Int64)
				it.InitialCredit = &a
				it.RemainingCredit = &b
			} else {
				var cfg effects.CreditConfig
				if err = json.Unmarshal([]byte(params), &cfg); err != nil {
					rows.Close()
					return out, err
				}
				if err = cfg.Validate(); err != nil {
					rows.Close()
					return out, err
				}
				n, _ := effects.Units(cfg.Credit)
				amount := effects.Money(n)
				it.InitialCredit = &amount
				it.RemainingCredit = &amount
			}
			if it.Expired {
				zero := effects.Money(0)
				it.RemainingCredit = &zero
			}
		}
		out.Items = append(out.Items, it)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

type InventoryChange struct {
	RequestID string `json:"request_id"`
	ItemID    int64  `json:"item_id"`
	Quantity  int    `json:"quantity"`
	Operation string `json:"operation"`
}

type InventoryDiscard struct {
	RequestID string `json:"request_id"`
	ItemID    int64  `json:"item_id"`
	Quantity  int64  `json:"quantity"`
}

// Discard only the confirmed expired quantity; preserve consumption receipts and newly expired units.
func (s *Store) DiscardInventory(ctx context.Context, userID int64, c InventoryDiscard) (bool, error) {
	if userID <= 0 || c.ItemID <= 0 || c.Quantity < 1 || c.Quantity > 9007199254740991 || len(c.RequestID) != 36 {
		return false, ErrInvalidShopData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(7214,hashtext($1::bigint::text))`, userID); err != nil {
		return false, err
	}
	var itemID, quantity int64
	err = tx.QueryRowContext(ctx, `SELECT item_id,quantity FROM inventory_discards WHERE user_id=$1 AND request_id=$2`, userID, c.RequestID).Scan(&itemID, &quantity)
	if err == nil {
		if itemID != c.ItemID || quantity != c.Quantity {
			return false, ErrInventoryConflict
		}
		return false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	err = tx.QueryRowContext(ctx, inventoryStockSQL+`SELECT quantity FROM stock WHERE item_id=$2 AND expired`, userID, c.ItemID).Scan(&quantity)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && quantity < c.Quantity) {
		return false, ErrInsufficientItem
	}
	if err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO inventory_discards(user_id,request_id,item_id,quantity) VALUES($1,$2,$3,$4)`, userID, c.RequestID, c.ItemID, c.Quantity); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// The same user lock as credit selection prevents deleting/resetting a unit being reserved.
func (s *Store) ChangeInventory(ctx context.Context, adminID, userID int64, c InventoryChange) (bool, error) {
	if adminID <= 0 || userID <= 0 || c.ItemID <= 0 || c.Quantity < 1 || c.Quantity > 1000000 || len(c.RequestID) != 36 || (c.Operation != "grant" && c.Operation != "delete") {
		return false, ErrInvalidShopData
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(7214,hashtext($1::bigint::text))`, userID); err != nil {
		return false, err
	}
	var previousAdmin, previousUser, previousItem int64
	var operation string
	var quantity int
	err = tx.QueryRowContext(ctx, `SELECT admin_id,user_id,item_id,operation,quantity FROM inventory_admin_changes WHERE request_id=$1`, c.RequestID).Scan(&previousAdmin, &previousUser, &previousItem, &operation, &quantity)
	if err == nil {
		if previousAdmin != adminID || previousUser != userID || previousItem != c.ItemID || operation != c.Operation || quantity != c.Quantity {
			return false, ErrInventoryConflict
		}
		return false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	var status string
	if err = tx.QueryRowContext(ctx, `SELECT status FROM items WHERE id=$1 FOR SHARE`, c.ItemID).Scan(&status); err != nil {
		return false, err
	}
	now := fmtTime(time.Now())
	var after int
	if c.Operation == "grant" {
		if status != "active" {
			return false, fmt.Errorf("%w: 只能赠送已启用的道具", ErrInvalidShopData)
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO user_items(user_id,item_id,quantity,created_at,updated_at) VALUES($1,$2,$3,$4,$4) ON CONFLICT(user_id,item_id) DO UPDATE SET quantity=user_items.quantity+EXCLUDED.quantity,updated_at=EXCLUDED.updated_at WHERE user_items.quantity<=2147483647-EXCLUDED.quantity RETURNING quantity`, userID, c.ItemID, c.Quantity, now).Scan(&after)
	} else {
		err = tx.QueryRowContext(ctx, `UPDATE user_items SET quantity=quantity-$3,updated_at=$4 WHERE user_id=$1 AND item_id=$2 AND quantity>=$3 RETURNING quantity`, userID, c.ItemID, c.Quantity, now).Scan(&after)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrInsufficientItem
	}
	if err != nil {
		return false, err
	}
	// Remove unused units first. A partially used unit retains its credit unless all units are deleted.
	if c.Operation == "delete" && after == 0 {
		if _, err = tx.ExecContext(ctx, `DELETE FROM user_item_credit WHERE user_id=$1 AND item_id=$2`, userID, c.ItemID); err != nil {
			return false, err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO inventory_admin_changes(request_id,admin_id,user_id,item_id,operation,quantity,quantity_after) VALUES($1,$2,$3,$4,$5,$6,$7)`, c.RequestID, adminID, userID, c.ItemID, c.Operation, c.Quantity, after); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	if c.Operation == "grant" {
		events.Publish("item.granted", userID, "admin:"+c.RequestID, map[string]string{"item_id": events.S(c.ItemID), "quantity": events.S(c.Quantity)})
	}
	return true, nil
}
