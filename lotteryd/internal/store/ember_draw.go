package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"lotteryd/internal/lottery"
	"math/big"
)

// 旧客户端仍使用固定回执；冒号隔离普通空投请求。
const emberAttempt = "ember:open"

var ErrEmberDrawLimit = errors.New("本场可抽次数已用尽")

func emberLimit(c lottery.AirdropConfig, draws int) error {
	if !c.CanSearch(draws) {
		return ErrEmberDrawLimit
	}
	return nil
}

var ErrEmberChanged = errors.New("参与规则已更新，请重新核对后开启")

func emberVersion(c lottery.AirdropConfig) string {
	c.NormalizeEntryCosts()
	raw, _ := json.Marshal(c)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:12])
}

func (s *Store) OpenEmber(ctx context.Context, uid, runID int64, usage *lottery.UserUsage, version string, attempts ...string) (AirdropClaim, error) {
	attempt := emberAttempt
	if len(attempts) > 0 && attempts[0] != "" {
		attempt = "ember:" + attempts[0]
	}
	return s.claimAirdrop(ctx, uid, runID, usage, nil, attempt, version)
}

// 调用方已锁定场次并复核资格。未到账的回执也占用本期预算。
func drawEmber(ctx context.Context, tx *sql.Tx, c lottery.AirdropConfig, runID, uid int64, email string, weight float64, wins int, result AirdropClaim) (AirdropClaim, error) {
	result.RunID = runID
	result.NextEntryCost = c.EntryCostFor(result.DrawCount)
	var spent int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(sum((result->>'amount_cents')::bigint),0) FROM airdrop_claims WHERE run_id=$1`, runID).Scan(&spent); err != nil {
		return result, err
	}
	ticket, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return result, err
	}
	low, high := c.Rewards.Pick(ticket.Int64(), spent, weight)
	if wins >= c.WinLimit() {
		low, high = 0, 0
	}
	a := c.Activity()
	if low > 0 && high >= low && !a.IsBlacklisted(email) {
		delta, err := rand.Int(rand.Reader, big.NewInt(high-low+1))
		if err != nil {
			return result, err
		}
		result.AmountCents = low + delta.Int64()
		result.Won = true
		result.Wins++
		// 复用普通抽奖的发奖序列，主站的 winner_id 在两种来源间保持唯一。
		if err = tx.QueryRowContext(ctx, `SELECT nextval(pg_get_serial_sequence('winners','id'))`).Scan(&result.WinnerID); err != nil {
			return result, err
		}
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return result, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO airdrop_claims(run_id,user_id,result,attempt_id) VALUES($1,$2,$3,$4)`, runID, uid, raw, result.AttemptID); err != nil {
		return result, err
	}
	result.SearchBlockedReason, err = airdropSearchBlocked(ctx, tx, uid, result.NextEntryCost)
	if err != nil {
		return result, err
	}
	raw, err = json.Marshal(result)
	if err != nil {
		return result, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE airdrop_claims SET result=$3 WHERE run_id=$1 AND user_id=$2 AND attempt_id=$4`, runID, uid, raw, result.AttemptID); err != nil {
		return result, err
	}
	return result, tx.Commit()
}
func (s *Store) MarkEmberPaid(ctx context.Context, uid, runID, winnerID int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE airdrop_claims SET result=result || '{"paid":true}'::jsonb WHERE run_id=$1 AND user_id=$2 AND (result->>'winner_id')::bigint=$3`, runID, uid, winnerID)
	return err
}
func (s *Store) UnpaidEmbers(ctx context.Context) ([]lottery.Winner, error) {
	rows, err := s.db.QueryContext(ctx, `WITH batch AS (
  SELECT run_id,user_id,attempt_id FROM airdrop_claims
  WHERE result ? 'winner_id' AND NOT (result ? 'paid')
    AND COALESCE((result->>'retried_at')::timestamptz,created_at)<now()-interval '30 seconds'
  ORDER BY COALESCE((result->>'retried_at')::timestamptz,created_at) LIMIT 30 FOR UPDATE SKIP LOCKED
 ) UPDATE airdrop_claims a SET result=result || jsonb_build_object('retried_at',now())
 FROM batch b WHERE (a.run_id,a.user_id,a.attempt_id)=(b.run_id,b.user_id,b.attempt_id)
 RETURNING a.run_id,a.user_id,(result->>'winner_id')::bigint,(result->>'amount_cents')::bigint`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var wins []lottery.Winner
	for rows.Next() {
		var w lottery.Winner
		var cents int64
		if err = rows.Scan(&w.ActivityID, &w.UserID, &w.ID, &cents); err != nil {
			return nil, err
		}
		w.Value = float64(cents) / 100
		wins = append(wins, w)
	}
	return wins, rows.Err()
}
