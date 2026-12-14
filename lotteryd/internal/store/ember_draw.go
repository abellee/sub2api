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

// 固定回执键，一人一场一次。冒号不能作为普通空投的客户端请求编号。
const emberAttempt = "ember:open"

var ErrEmberChanged = errors.New("参与规则已更新，请重新核对后开启")

func emberVersion(c lottery.AirdropConfig) string {
	c.NormalizeEntryCosts()
	raw, _ := json.Marshal(c)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:12])
}

func (s *Store) OpenEmber(ctx context.Context, uid, runID int64, usage *lottery.UserUsage, version string) (AirdropClaim, error) {
	return s.claimAirdrop(ctx, uid, runID, usage, nil, emberAttempt, version)
}

// 调用方已锁定场次并复核资格。未到账的回执也占用本期预算。
func drawEmber(ctx context.Context, tx *sql.Tx, c lottery.AirdropConfig, runID, uid int64, email string, weight float64) (AirdropClaim, error) {
	result := AirdropClaim{RunID: runID}
	var spent int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(sum((result->>'amount_cents')::bigint),0) FROM airdrop_claims WHERE run_id=$1`, runID).Scan(&spent); err != nil {
		return result, err
	}
	ticket, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return result, err
	}
	low, high := c.Rewards.Pick(ticket.Int64(), spent, weight)
	a := c.Activity()
	if low > 0 && high >= low && !a.IsBlacklisted(email) {
		delta, err := rand.Int(rand.Reader, big.NewInt(high-low+1))
		if err != nil {
			return result, err
		}
		result.AmountCents = low + delta.Int64()
		result.Won = true
		// 复用普通抽奖的发奖序列，主站的 winner_id 在两种来源间保持唯一。
		if err = tx.QueryRowContext(ctx, `SELECT nextval(pg_get_serial_sequence('winners','id'))`).Scan(&result.WinnerID); err != nil {
			return result, err
		}
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return result, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO airdrop_claims(run_id,user_id,result,attempt_id) VALUES($1,$2,$3,$4)`, runID, uid, raw, emberAttempt); err != nil {
		return result, err
	}
	return result, tx.Commit()
}
func (s *Store) MarkEmberPaid(ctx context.Context, uid, runID int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE airdrop_claims SET result=result || '{"paid":true}'::jsonb WHERE run_id=$1 AND user_id=$2 AND attempt_id=$3`, runID, uid, emberAttempt)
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
