package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"lotteryd/internal/lottery"
	"time"
)

type AirdropEntry struct {
	EnteredAt           time.Time                `json:"entered_at"`
	EntryCount          int                      `json:"entry_count"`
	Cost                lottery.AirdropEntryCost `json:"cost"`
	NextEntryCost       lottery.AirdropEntryCost `json:"next_entry_cost"`
	SearchBlockedReason string                   `json:"search_blocked_reason"`
}

var ErrAirdropEntryEnded = errors.New("本次入场请求已结束，请重新进入")
var ErrAirdropSearchRequired = errors.New("本次搜索已结束，请选择继续搜寻后再开箱")

func (s *Store) EnterAirdrop(ctx context.Context, uid, runID int64) (time.Time, error) {
	entry, err := s.EnterAirdropWithUsage(ctx, uid, runID, nil, fmt.Sprintf("entry-%d", time.Now().UnixNano()))
	return entry.EnteredAt, err
}
func (s *Store) EnterAirdropWithUsage(ctx context.Context, uid, runID int64, usage *lottery.UserUsage, requestID string) (AirdropEntry, error) {
	out := AirdropEntry{}
	if uid <= 0 || runID <= 0 {
		return out, ErrNotJoinable
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(7215,hashtext($1::bigint::text))`, uid); err != nil {
		return out, err
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT r.snapshot FROM airdrop_runs r JOIN airdrop_configs c ON c.id=r.config_id WHERE r.id=$1 AND NOT c.deleted AND (c.config->>'enabled')::boolean AND r.starts_at<=clock_timestamp() AND r.ends_at>clock_timestamp() FOR UPDATE OF r FOR SHARE OF c`, runID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotJoinable
	}
	if err != nil {
		return out, err
	}
	var c lottery.AirdropConfig
	if err = json.Unmarshal(raw, &c); err != nil {
		return out, err
	}
	c.NormalizeEntryCosts()
	if err = c.Validate(); err != nil {
		return out, err
	}
	if c.IsEmber() || !c.AllowsUser(uid) {
		return out, ErrNotJoinable
	}
	var accepted sql.NullTime
	var closed bool
	err = tx.QueryRowContext(ctx, `SELECT entered_at,entry_count,closed FROM airdrop_visits WHERE run_id=$1 AND user_id=$2 FOR UPDATE`, runID, uid).Scan(&accepted, &out.EntryCount, &closed)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotJoinable
	}
	if err != nil {
		return out, err
	}
	if closed {
		return out, ErrNotJoinable
	}
	var draws int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM airdrop_claims WHERE run_id=$1 AND user_id=$2`, runID, uid).Scan(&draws); err != nil {
		return out, err
	}
	var old AirdropEntry
	err = tx.QueryRowContext(ctx, `SELECT entered_at,entry_count,cost FROM airdrop_entries WHERE run_id=$1 AND user_id=$2 AND request_id=$3`, runID, uid, requestID).Scan(&old.EnteredAt, &old.EntryCount, &raw)
	if err == nil {
		if !accepted.Valid || !accepted.Time.Equal(old.EnteredAt) {
			return out, ErrAirdropEntryEnded
		}
		if err = json.Unmarshal(raw, &old.Cost); err != nil {
			return out, err
		}
		old.NextEntryCost, err = airdropSearchCost(ctx, tx, uid, runID, c, draws)
		if err != nil {
			return out, err
		}
		old.SearchBlockedReason, err = airdropSearchBlocked(ctx, tx, uid, old.NextEntryCost)
		if err != nil {
			return out, err
		}
		return old, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if usage == nil {
		usage = &lottery.UserUsage{UserID: uid}
	}
	a := c.Activity()
	el := a.Evaluate(usage, time.Now())
	if usage.UserID != uid || !el.Eligible {
		return out, ErrNotEligible
	}
	if !a.Visibility.ShowsTo(usage.Email, true) {
		return out, ErrNotVisible
	}
	if err = s.checkAirdropRepeat(ctx, tx, c, uid, runID); err != nil {
		return out, err
	}
	var count int64
	var played bool
	if err = tx.QueryRowContext(ctx, `SELECT count(DISTINCT user_id),COALESCE(bool_or(user_id=$2),false) FROM airdrop_claims WHERE run_id=$1`, runID, uid).Scan(&count, &played); err != nil {
		return out, err
	}
	if c.MaxParticipants > 0 && count >= c.MaxParticipants && !played {
		return out, ErrActivityFull
	}
	out.Cost = lottery.AirdropEntryCost{Kind: "none"}
	if !c.CanSearch(draws) {
		// Entering to view the scene is free after searches are exhausted.
		out.NextEntryCost = out.Cost
		err = tx.QueryRowContext(ctx, `UPDATE airdrop_visits SET entered_at=clock_timestamp(),minimized=false,declined=false WHERE run_id=$1 AND user_id=$2 RETURNING entered_at`, runID, uid).Scan(&out.EnteredAt)
		if err != nil {
			return out, err
		}
		return out, tx.Commit()
	}
	if accepted.Valid && out.EntryCount > draws {
		// Re-entering does not consume resources or another search.
		out.EnteredAt = accepted.Time
	} else {
		if out.EntryCount <= draws {
			out.EntryCount = draws + 1
		}
		err = tx.QueryRowContext(ctx, `UPDATE airdrop_visits v SET entered_at=clock_timestamp(),entry_count=$3,minimized=false,declined=false FROM airdrop_runs r WHERE v.run_id=r.id AND v.run_id=$1 AND v.user_id=$2 AND r.ends_at>clock_timestamp() RETURNING v.entered_at`, runID, uid, out.EntryCount).Scan(&out.EnteredAt)
		if errors.Is(err, sql.ErrNoRows) {
			return out, ErrNotJoinable
		}
		if err != nil {
			return out, err
		}
	}
	out.NextEntryCost, err = airdropSearchCost(ctx, tx, uid, runID, c, draws)
	if err != nil {
		return out, err
	}
	out.SearchBlockedReason, err = airdropSearchBlocked(ctx, tx, uid, out.NextEntryCost)
	if err != nil {
		return out, err
	}
	raw, err = json.Marshal(out.Cost)
	if err != nil {
		return out, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO airdrop_entries(run_id,user_id,request_id,entered_at,entry_count,cost) VALUES($1,$2,$3,$4,$5,$6)`, runID, uid, requestID, out.EnteredAt, out.EntryCount, raw)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

// Entry tickets are spent as inventory, without triggering their configured effect.
func consumeAirdropEntryItems(ctx context.Context, tx *sql.Tx, uid, itemID int64, quantity int) error {
	if err := lockItemStock(ctx, tx, uid, itemID); err != nil {
		return err
	}
	for quantity > 0 {
		stock, err := firstItemStock(ctx, tx, uid, itemID, false, time.Now())
		if err != nil {
			return err
		}
		n := min(stock.Quantity, quantity)
		if err = deductItemBatch(ctx, tx, uid, itemID, stock.BatchID, n, false); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM user_item_credit WHERE user_id=$1 AND item_id=$2 AND batch_id=$3`, uid, itemID, stock.BatchID); err != nil {
			return err
		}
		quantity -= n
	}
	return nil
}
