package store

import (
	"context"
	"database/sql"
	"fmt"
	"lotteryd/internal/lottery"
	"time"
)

type airdropCostReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// A reservation paid by an older version must not be charged again.
func airdropSearchCost(ctx context.Context, db airdropCostReader, uid, runID int64, c lottery.AirdropConfig, draws int) (lottery.AirdropEntryCost, error) {
	cost := c.EntryCostFor(draws)
	if cost.Kind != "points" && cost.Kind != "item" {
		return cost, nil
	}
	var prepaid bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM airdrop_entries e JOIN airdrop_visits v USING(run_id,user_id) WHERE e.run_id=$1 AND e.user_id=$2 AND e.entry_count>$3 AND e.cost->>'kind' IN ('points','item') AND (e.cost->>'quantity')::bigint>0)`, runID, uid, draws).Scan(&prepaid)
	if prepaid {
		cost = lottery.AirdropEntryCost{Kind: "none"}
	}
	if err == nil && cost.Kind == "item" {
		err = db.QueryRowContext(ctx, `SELECT name FROM items WHERE id=$1`, cost.ItemID).Scan(&cost.ItemName)
	}
	return cost, err
}

func airdropSearchBlocked(ctx context.Context, db airdropCostReader, uid int64, cost lottery.AirdropEntryCost) (string, error) {
	return entryCostBlocked(ctx, db, uid, cost, "搜寻")
}

func entryCostBlocked(ctx context.Context, db airdropCostReader, uid int64, cost lottery.AirdropEntryCost, action string) (string, error) {
	var available int64
	switch cost.Kind {
	case "points":
		if err := db.QueryRowContext(ctx, `SELECT COALESCE((SELECT balance FROM user_points WHERE user_id=$1),0)`, uid).Scan(&available); err != nil {
			return "", err
		}
		if available < cost.Quantity {
			return fmt.Sprintf("积分不足，%s需要 %d 积分", action, cost.Quantity), nil
		}
	case "item":
		if err := db.QueryRowContext(ctx, inventoryStockSQL+`SELECT COALESCE(SUM(s.quantity),0) FROM stock s JOIN items i ON i.id=s.item_id WHERE s.item_id=$2 AND NOT s.expired AND i.status='active'`, uid, cost.ItemID).Scan(&available); err != nil {
			return "", err
		}
		if available < cost.Quantity {
			return fmt.Sprintf("道具不足，%s需要 %s ×%d", action, cost.ItemName, cost.Quantity), nil
		}
	}
	return "", nil
}

func (s *Store) chargeEntry(ctx context.Context, tx *sql.Tx, uid, runID int64, draw int, cost lottery.AirdropEntryCost, ember bool) error {
	source, note := "airdrop_search", "空投搜寻（一次抽奖）"
	if ember {
		source, note = "ember_open", "余烬回响开启宝箱"
	}
	ref := fmt.Sprintf("%d:%d:%d", runID, uid, draw)
	switch cost.Kind {
	case "points":
		balance, err := s.applyPointsDelta(tx, uid, -cost.Quantity)
		if err != nil {
			return err
		}
		_, err = insertPointsTxn(tx, PointsTransaction{UserID: uid, Delta: -cost.Quantity, BalanceAfter: balance.Balance, Kind: "spend", Source: source, RefType: source, RefID: ref, Note: note, ExtJSON: "{}", CreatedAt: fmtTime(time.Now().UTC())})
		return err
	case "item":
		var active bool
		if err := tx.QueryRowContext(ctx, `SELECT status='active' FROM items WHERE id=$1 FOR SHARE`, cost.ItemID).Scan(&active); err != nil || !active {
			return ErrInvalidShopData
		}
		if err := consumeAirdropEntryItems(ctx, tx, uid, cost.ItemID, int(cost.Quantity)); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO item_usage_records(user_id,item_id,quantity,ref_type,ref_id,note,ext_json,created_at) VALUES($1,$2,$3,$4,$5,$6,'{}',$7)`, uid, cost.ItemID, cost.Quantity, source, ref, note, fmtTime(time.Now().UTC()))
		return err
	}
	return nil
}
