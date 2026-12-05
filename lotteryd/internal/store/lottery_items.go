package store

import (
	"context"
	"database/sql"
	"fmt"
	"lotteryd/internal/lottery"
)

const lotteryItemSchemaSQL = `
ALTER TABLE prizes ADD COLUMN IF NOT EXISTS item_id BIGINT NOT NULL DEFAULT 0;
ALTER TABLE winners ADD COLUMN IF NOT EXISTS item_id BIGINT NOT NULL DEFAULT 0;
ALTER TABLE winners ADD COLUMN IF NOT EXISTS grant_id BIGINT NOT NULL DEFAULT 0;
`

const prizeReadColumns = `p.id,p.activity_id,CASE WHEN p.prize_type='item' THEN COALESCE(i.name,p.name) ELSE p.name END,p.prize_type,p.value,p.weight,p.stock,p.granted_count,p.codes_json,p.item_id,COALESCE(i.cover_asset,'')`
const prizeReadFrom = ` FROM prizes p LEFT JOIN items i ON p.prize_type='item' AND i.id=p.item_id`

func resolveLotteryItemPrize(db interface{ QueryRow(string, ...any) *sql.Row }, p *lottery.Prize) error {
	if p.PrizeType != lottery.PrizeItem {
		p.ItemID = 0
		return nil
	}
	if err := p.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidShopData, err)
	}
	if err := db.QueryRow(`SELECT name FROM items WHERE id=$1 AND status='active'`, p.ItemID).Scan(&p.Name); err != nil {
		return fmt.Errorf("%w: 道具不存在或已停用", ErrInvalidShopData)
	}
	p.Codes = nil
	return nil
}

func (s *Store) ResolveLotteryPrizes(prizes []lottery.Prize) error {
	for i := range prizes {
		if err := resolveLotteryItemPrize(s.db, &prizes[i]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ResolveLotteryPrizeSpecs(prizes []lottery.PrizeSpec) error {
	for i := range prizes {
		p := lottery.Prize{Name: prizes[i].Name, PrizeType: prizes[i].PrizeType, ItemID: prizes[i].ItemID, Value: prizes[i].Value, Stock: prizes[i].Stock, Weight: prizes[i].Weight}
		if err := resolveLotteryItemPrize(s.db, &p); err != nil {
			return err
		}
		prizes[i].Name = p.Name
		prizes[i].ItemID = p.ItemID
		if p.PrizeType == lottery.PrizeItem {
			prizes[i].Codes = nil
		}
	}
	return nil
}

// The winner receipt, inventory and WebSocket receipt commit together. Retrying never grants twice.
func (s *Store) FulfillLotteryItem(ctx context.Context, winnerID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var uid, itemID int64
	var value float64
	var kind, status string
	if err = tx.QueryRowContext(ctx, `SELECT user_id,item_id,value,prize_type,fulfillment FROM winners WHERE id=$1 FOR UPDATE`, winnerID).Scan(&uid, &itemID, &value, &kind, &status); err != nil {
		return err
	}
	if kind != lottery.PrizeItem {
		return ErrInvalidShopData
	}
	if status == lottery.FulfillmentDone {
		return nil
	}
	p := lottery.Prize{PrizeType: kind, ItemID: itemID, Value: value, Stock: 1}
	if err = resolveLotteryItemPrize(tx, &p); err != nil {
		return err
	}
	if err = grantEventItems(ctx, tx, uid, EventAction{Kind: "grant_item", ItemID: itemID, Quantity: int(value)}); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE winners SET fulfillment='done',error='',note='道具已发放到我的道具',grant_id=currval(pg_get_serial_sequence('item_grants','id')) WHERE id=$1`, winnerID); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.notifyItemGrants()
	return s.changed(nil)
}
