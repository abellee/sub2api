package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"lotteryd/internal/lottery"
)

func syncAirdropProbabilities(ctx context.Context, tx *sql.Tx, c lottery.AirdropConfig) error {
	rows, err := tx.QueryContext(ctx, `SELECT id,snapshot FROM airdrop_runs WHERE config_id=$1 AND starts_at<=clock_timestamp() AND ends_at>clock_timestamp() FOR UPDATE`, c.ID)
	if err != nil {
		return err
	}
	type update struct {
		id   int64
		pool lottery.AirdropConfig
	}
	var updates []update
	for rows.Next() {
		var u update
		var raw []byte
		if err = rows.Scan(&u.id, &raw); err != nil {
			rows.Close()
			return err
		}
		if err = json.Unmarshal(raw, &u.pool); err != nil {
			rows.Close()
			return err
		}
		updates = append(updates, u)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, u := range updates {
		if len(u.pool.Prizes) != len(c.Prizes) {
			return errors.Join(ErrInvalidShopData, errors.New("进行中的空投请只修改概率，新增或移除奖品请另建空投"))
		}
		for i := range u.pool.Prizes {
			p := &u.pool.Prizes[i]
			found := false
			for _, next := range c.Prizes {
				if p.ItemID == next.ItemID {
					p.Probability = next.Probability
					p.RepeatWinDecayPercent = next.RepeatWinDecayPercent
					found = true
					break
				}
			}
			if !found || p.PrizeType == "" {
				return errors.Join(ErrInvalidShopData, errors.New("进行中的空投请保留原道具，旧版无库存奖池请另建空投"))
			}
		}
		u.pool.DrawMode = "probability"
		u.pool.RepeatWinDecayPercent = c.RepeatWinDecayPercent
		if err = u.pool.Validate(); err != nil {
			return err
		}
		raw, err := json.Marshal(u.pool)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE airdrop_runs SET snapshot=$2 WHERE id=$1`, u.id, raw); err != nil {
			return err
		}
	}
	return nil
}
