package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"lotteryd/internal/lottery"
	"math"
	"math/big"
	mathrand "math/rand"
)

func (s *Store) AirdropConfig(ctx context.Context, runID int64) (lottery.AirdropConfig, error) {
	var c lottery.AirdropConfig
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT snapshot FROM airdrop_runs WHERE id=$1`, runID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, err
	}
	err = json.Unmarshal(raw, &c)
	c.NormalizeEntryCosts()
	return c, err
}

func (s *Store) AirdropReceipt(ctx context.Context, uid, runID int64, attempts ...string) (*AirdropClaim, error) {
	attemptID := ""
	if len(attempts) > 0 {
		attemptID = attempts[0]
	}
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT result FROM airdrop_claims WHERE run_id=$1 AND user_id=$2 AND attempt_id=$3`, runID, uid, attemptID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var receipt AirdropClaim
	err = json.Unmarshal(raw, &receipt)
	if err == nil && receipt.Item == nil && receipt.Won && receipt.GrantID > 0 {
		// Old receipts have no artwork snapshot. Resolve the awarded grant, never current stock.
		grant, grantErr := scanItemGrant(s.db.QueryRowContext(ctx, itemGrantSelect+` WHERE g.id=$1 AND g.user_id=$2`, receipt.GrantID, uid))
		if grantErr == nil {
			receipt.Item = &grant
		} else if !errors.Is(grantErr, sql.ErrNoRows) {
			return nil, grantErr
		}
	}
	return &receipt, err
}

func (s *Store) checkAirdropRepeat(ctx context.Context, tx *sql.Tx, c lottery.AirdropConfig, uid int64, runIDs ...int64) error {
	runID := int64(0)
	if len(runIDs) > 0 {
		runID = runIDs[0]
	}
	policy, _ := lottery.NormalizeRepeatPolicy(c.RepeatPolicy)
	if policy == lottery.RepeatUnlimited {
		return nil
	}
	var hit bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM airdrop_claims x JOIN airdrop_runs r ON r.id=x.run_id JOIN airdrop_configs c ON c.id=r.config_id WHERE x.user_id=$1 AND r.id<>$5 AND (r.config_id=$2 OR $3<>'' AND COALESCE(c.config->>'repeat_group','')=$3) AND ($4<>'win_once' OR (x.result->>'won')::boolean))`, uid, c.ID, c.RepeatGroup, policy, runID).Scan(&hit)
	if err != nil {
		return err
	}
	if !hit && c.RepeatGroup != "" {
		table := "participants"
		suffix := " AND t.removed_at=''"
		if policy == lottery.RepeatWinOnce {
			table = "winners"
			suffix = ""
		}
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+table+` t JOIN activities a ON a.id=t.activity_id WHERE t.user_id=$1 AND a.repeat_group=$2`+suffix+`)`, uid, c.RepeatGroup).Scan(&hit)
		if err != nil {
			return err
		}
	}
	if hit {
		if policy == lottery.RepeatWinOnce {
			return ErrRepeatWin
		}
		return ErrRepeatJoin
	}
	return nil
}

func (s *Store) AirdropRepeatBlocked(ctx context.Context, c lottery.AirdropConfig, uid int64, runIDs ...int64) (bool, error) {
	if c.RepeatPolicy == "" || c.RepeatPolicy == lottery.RepeatUnlimited {
		return false, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	err = s.checkAirdropRepeat(ctx, tx, c, uid, runIDs...)
	if errors.Is(err, ErrRepeatWin) || errors.Is(err, ErrRepeatJoin) {
		return true, nil
	}
	return false, err
}

// Only the locked run can consume its stock. A fixed participant cap also leaves
// empty slots so early clicks do not automatically take every prize.
func pickAirdropPrize(ctx context.Context, tx *sql.Tx, c lottery.AirdropConfig, runID, count int64, multiplier float64, uid int64, candidates []lottery.Participant) (*lottery.AirdropPrize, *int, error) {
	used := make(map[int]int64)
	userWins := make(map[int64]int)
	rows, err := tx.QueryContext(ctx, `SELECT (result->>'prize_index')::int,count(*),count(*) FILTER(WHERE user_id=$2) FROM airdrop_claims WHERE run_id=$1 AND (result->>'won')::boolean AND result ? 'prize_index' GROUP BY 1`, runID, uid)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var index int
		var n int64
		var wins int
		if err = rows.Scan(&index, &n, &wins); err != nil {
			rows.Close()
			return nil, nil, err
		}
		used[index] = n
		if index >= 0 && index < len(c.Prizes) {
			userWins[c.Prizes[index].ItemID] = wins
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, nil, err
	}
	remaining := make([]int64, len(c.Prizes))
	var stock int64
	for i, p := range c.Prizes {
		remaining[i] = p.Stock - used[i]
		if remaining[i] <= 0 {
			continue
		}
		stock += remaining[i]
	}
	if stock <= 0 {
		return nil, nil, nil
	}
	if c.DrawMode == "probability" {
		roll, err := rand.Int(rand.Reader, big.NewInt(1000000))
		if err != nil {
			return nil, nil, err
		}
		index := c.ProbabilityPrizeIndex(int(roll.Int64()), userWins)
		if index < 0 || remaining[index] <= 0 {
			return nil, nil, nil
		}
		prize := c.Prizes[index]
		return &prize, &index, nil
	}
	seed, err := rand.Int(rand.Reader, big.NewInt(1<<62))
	if err != nil {
		return nil, nil, err
	}
	rng := mathrand.New(mathrand.NewSource(seed.Int64()))
	a := c.Activity()
	for i, p := range c.Prizes {
		a.Prizes = append(a.Prizes, lottery.Prize{ID: int64(i + 1), ItemID: p.ItemID, Name: p.Name, PrizeType: lottery.PrizeItem, Value: p.Value, Weight: p.Weight, Stock: p.Stock, GrantedCount: used[i]})
	}
	if c.MaxParticipants == 0 && candidates != nil {
		claimed := map[int64]bool{}
		rows, e := tx.QueryContext(ctx, `SELECT user_id FROM airdrop_claims WHERE run_id=$1 GROUP BY user_id HAVING count(*) FILTER(WHERE (result->>'won')::boolean)>=$2`, runID, c.WinLimit())
		if e != nil {
			return nil, nil, e
		}
		for rows.Next() {
			var id int64
			if e = rows.Scan(&id); e != nil {
				rows.Close()
				return nil, nil, e
			}
			claimed[id] = true
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return nil, nil, e
		}
		pool := make([]lottery.Participant, 0, len(candidates))
		found := false
		for _, user := range candidates {
			if claimed[user.UserID] {
				continue
			}
			if user.UserID == uid {
				user.Weight = multiplier
				found = true
			}
			pool = append(pool, user)
		}
		if !found {
			pool = append(pool, lottery.Participant{UserID: uid, Weight: multiplier})
		}
		for _, winner := range lottery.DrawPlan(&a, pool, rng) {
			if winner.UserID == uid {
				index := int(winner.Prize.ID) - 1
				p := c.Prizes[index]
				return &p, &index, nil
			}
		}
		return nil, nil, nil
	}
	roll, err := rand.Int(rand.Reader, big.NewInt(1<<53))
	if err != nil {
		return nil, nil, err
	}
	if c.MaxParticipants > 0 && float64(roll.Int64())/(1<<53) >= math.Min(1, float64(stock)*multiplier/(float64(c.MaxParticipants-count)-1+multiplier)) {
		return nil, nil, nil
	}
	available := []lottery.Prize{}
	for i, p := range a.Prizes {
		if remaining[i] > 0 {
			available = append(available, p)
		}
	}
	if selected := lottery.WeightedPick(available, lottery.Prize.EffectiveWeight, rng); selected >= 0 {
		index := int(available[selected].ID) - 1
		p := c.Prizes[index]
		return &p, &index, nil
	}
	return nil, nil, nil
}
