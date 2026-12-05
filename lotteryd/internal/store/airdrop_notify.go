package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"lotteryd/internal/lottery"
	"time"
)

type AirdropNotification struct {
	Run     AirdropRun
	Stage   string
	Channel string
	UserIDs []int64
}

func (s *Store) DueAirdropNotifications(ctx context.Context, now time.Time) ([]AirdropNotification, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.id,r.starts_at,r.ends_at,r.snapshot FROM airdrop_runs r JOIN airdrop_configs c ON c.id=r.config_id WHERE (NOT c.deleted AND (c.config->>'enabled')::boolean OR r.ends_at<=$1) AND r.starts_at<=$1 AND r.ends_at>$1-INTERVAL '1 day'`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AirdropNotification{}
	for rows.Next() {
		var r AirdropRun
		var raw []byte
		if err = rows.Scan(&r.ID, &r.StartsAt, &r.EndsAt, &raw); err != nil {
			return nil, err
		}
		var c lottery.AirdropConfig
		if err = json.Unmarshal(raw, &c); err != nil {
			return nil, err
		}
		r.Name = c.Name
		r.Config = c
		var userIDs []int64
		if c.Audience == "users" {
			userIDs = append([]int64{}, c.UserIDs...)
		}
		// A short run may start and end between checks; retain both events.
		for _, ch := range c.NotifyStart {
			if (c.Audience == "users" || lottery.NormalizeItemVisibility(c.Visibility).Mode != lottery.VisibilityAll) && ch == "group" {
				continue
			}
			out = append(out, AirdropNotification{Run: r, Stage: "started", Channel: ch, UserIDs: userIDs})
		}
		if !now.Before(r.EndsAt) {
			for _, ch := range c.NotifyEnd {
				if (c.Audience == "users" || lottery.NormalizeItemVisibility(c.Visibility).Mode != lottery.VisibilityAll) && ch == "group" {
					continue
				}
				out = append(out, AirdropNotification{Run: r, Stage: "ended", Channel: ch, UserIDs: userIDs})
			}
		}
	}
	return out, rows.Err()
}
func (s *Store) ClaimAirdropNotification(ctx context.Context, n AirdropNotification) (bool, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `INSERT INTO airdrop_push_log(run_id,stage,channel,available_at) VALUES($1,$2,$3,clock_timestamp()+INTERVAL '2 minutes') ON CONFLICT(run_id,stage,channel) DO UPDATE SET available_at=EXCLUDED.available_at WHERE NOT airdrop_push_log.sent AND airdrop_push_log.available_at<=clock_timestamp() RETURNING run_id`, n.Run.ID, n.Stage, n.Channel).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
func (s *Store) FinishAirdropNotification(ctx context.Context, n AirdropNotification, sent bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE airdrop_push_log SET sent=$4,available_at=clock_timestamp()+INTERVAL '30 seconds' WHERE run_id=$1 AND stage=$2 AND channel=$3`, n.Run.ID, n.Stage, n.Channel, sent)
	return err
}
