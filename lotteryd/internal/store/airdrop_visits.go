package store

import (
	"context"
	"database/sql"
	"errors"
	"lotteryd/internal/lottery"
	"time"
)

var ErrAirdropExhausted = errors.New("本次空投物资已发放完毕，不会扣除入场消耗")
var ErrAirdropWinLimit = errors.New("本期中奖次数已用完，不会扣除积分")

func airdropUserWins(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, uid, runID int64) (int, error) {
	var wins int
	err := db.QueryRowContext(ctx, `SELECT count(*) FROM airdrop_claims WHERE run_id=$1 AND user_id=$2 AND (result->>'won')::boolean`, runID, uid).Scan(&wins)
	return wins, err
}

func airdropStockAvailable(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, c lottery.AirdropConfig, runID int64) (bool, error) {
	if len(c.Prizes) == 0 {
		return false, nil
	}
	if c.Prizes[0].PrizeType == "" {
		return true, nil
	}
	var stock int64
	for _, p := range c.Prizes {
		stock += p.Stock
	}
	var wins int64
	err := db.QueryRowContext(ctx, `SELECT count(*) FROM airdrop_claims WHERE run_id=$1 AND (result->>'won')::boolean`, runID).Scan(&wins)
	return wins < stock, err
}

func (s *Store) AirdropAvailable(ctx context.Context, c lottery.AirdropConfig, runID int64, userIDs ...int64) (bool, error) {
	available, err := airdropStockAvailable(ctx, s.db, c, runID)
	if err != nil || !available || c.MaxParticipants == 0 {
		return available, err
	}
	var count int64
	err = s.db.QueryRowContext(ctx, `SELECT count(DISTINCT user_id) FROM airdrop_claims WHERE run_id=$1`, runID).Scan(&count)
	if err == nil && count >= c.MaxParticipants && len(userIDs) > 0 {
		var played bool
		err = s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM airdrop_claims WHERE run_id=$1 AND user_id=$2)`, runID, userIDs[0]).Scan(&played)
		return played, err
	}
	return count < c.MaxParticipants, err
}

// Invitation availability follows the run's closing time, including after postponing.
func (s *Store) InviteAirdrop(ctx context.Context, uid, runID int64) (deadline time.Time, entered *time.Time, minimized bool, err error) {
	_, err = s.db.ExecContext(ctx, `INSERT INTO airdrop_visits(run_id,user_id,invite_deadline) SELECT r.id,$2,r.ends_at FROM airdrop_runs r JOIN airdrop_configs c ON c.id=r.config_id WHERE r.id=$1 AND r.starts_at<=clock_timestamp() AND r.ends_at>clock_timestamp() AND NOT c.deleted AND (c.config->>'enabled')::boolean ON CONFLICT(run_id,user_id) DO UPDATE SET invite_deadline=EXCLUDED.invite_deadline`, runID, uid)
	if err != nil {
		return
	}
	var accepted sql.NullTime
	err = s.db.QueryRowContext(ctx, `SELECT r.ends_at,v.entered_at,v.minimized OR v.declined FROM airdrop_visits v JOIN airdrop_runs r ON r.id=v.run_id JOIN airdrop_configs c ON c.id=r.config_id WHERE v.run_id=$1 AND v.user_id=$2 AND NOT v.closed AND r.starts_at<=clock_timestamp() AND r.ends_at>clock_timestamp() AND NOT c.deleted AND (c.config->>'enabled')::boolean`, runID, uid).Scan(&deadline, &accepted, &minimized)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotJoinable
	}
	if accepted.Valid {
		entered = &accepted.Time
	}
	return
}

func (s *Store) DeclineAirdrop(ctx context.Context, uid, runID int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE airdrop_visits SET minimized=true,declined=false,entered_at=NULL WHERE run_id=$1 AND user_id=$2 AND NOT closed`, runID, uid)
	return err
}

// Closing is final for this run; serialize it with opening so later draws cannot pass it.
func (s *Store) CloseAirdrop(ctx context.Context, uid, runID int64) error {
	if uid <= 0 || runID <= 0 {
		return ErrNotJoinable
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(7215,hashtext($1::bigint::text))`, uid); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO airdrop_visits(run_id,user_id,invite_deadline,closed) SELECT r.id,$2,r.ends_at,true FROM airdrop_runs r JOIN airdrop_configs c ON c.id=r.config_id WHERE r.id=$1 AND r.starts_at<=clock_timestamp() AND r.ends_at>clock_timestamp() AND NOT c.deleted AND (c.config->>'enabled')::boolean ON CONFLICT(run_id,user_id) DO UPDATE SET closed=true,entered_at=NULL,minimized=false`, runID, uid)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrNotJoinable
	}
	return tx.Commit()
}

func (s *Store) RequireAirdropEntry(ctx context.Context, uid, runID int64) error {
	var allowed bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM airdrop_visits WHERE run_id=$1 AND user_id=$2 AND entered_at IS NOT NULL AND NOT declined AND NOT closed)`, runID, uid).Scan(&allowed)
	if err == nil && !allowed {
		return ErrNotJoinable
	}
	return err
}
