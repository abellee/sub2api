package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"lotteryd/internal/lottery"
	"slices"
	"time"
)

type AirdropNotification struct {
	Run      AirdropRun
	Stage    string
	Channel  string
	UserIDs  []int64
	snapshot []byte
}

// Queue only the nearest arrival on publication. The daily scheduler also
// prepares tomorrow's run, but must never publish a second preview.
func queueAirdropPreview(ctx context.Context, tx *sql.Tx, c lottery.AirdropConfig, previous []string) error {
	var channels []string
	for _, ch := range c.NotifyPreview {
		if !slices.Contains(previous, ch) {
			channels = append(channels, ch)
		}
	}
	if len(channels) == 0 {
		return nil
	}
	if err := scheduleAirdrop(ctx, tx, c, time.Now()); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO airdrop_push_log(run_id,stage,channel)
		SELECT r.id,'preview',ch FROM (
			SELECT id FROM airdrop_runs WHERE config_id=$1 AND starts_at>clock_timestamp()
			ORDER BY starts_at LIMIT 1
		) r CROSS JOIN unnest($2::text[]) ch ON CONFLICT DO NOTHING`, c.ID, channels)
	return err
}

func deleteFutureAirdrops(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, `WITH future AS (
		SELECT id FROM airdrop_runs WHERE config_id=$1 AND starts_at>clock_timestamp() FOR UPDATE
	), cleared AS (
		DELETE FROM airdrop_push_log WHERE run_id IN (SELECT id FROM future)
	) DELETE FROM airdrop_runs WHERE id IN (SELECT id FROM future)`, id)
	return err
}

func (s *Store) DueAirdropNotifications(ctx context.Context, now time.Time) ([]AirdropNotification, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.id,r.starts_at,r.ends_at,r.snapshot,COALESCE(p.channel,'')
		FROM airdrop_runs r JOIN airdrop_configs c ON c.id=r.config_id
		LEFT JOIN airdrop_push_log p ON r.starts_at>$1 AND p.run_id=r.id AND p.stage='preview'
			AND NOT p.sent AND p.available_at<=clock_timestamp() AND r.snapshot->'notify_preview' ? p.channel
		WHERE (NOT c.deleted AND (c.config->>'enabled')::boolean OR r.ends_at<=$1)
			AND (r.starts_at<=$1 OR p.channel IS NOT NULL) AND r.ends_at>$1-INTERVAL '1 day'
		ORDER BY r.starts_at DESC`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AirdropNotification{}
	for rows.Next() {
		var r AirdropRun
		var raw []byte
		var previewChannel string
		if err = rows.Scan(&r.ID, &r.StartsAt, &r.EndsAt, &raw, &previewChannel); err != nil {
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
		allowGroup := c.Audience != "users" && lottery.NormalizeItemVisibility(c.Visibility).Mode == lottery.VisibilityAll
		add := func(stage string, channels ...string) {
			for _, ch := range channels {
				if !allowGroup && ch == "group" {
					continue
				}
				out = append(out, AirdropNotification{Run: r, Stage: stage, Channel: ch, UserIDs: userIDs, snapshot: raw})
			}
		}
		if previewChannel != "" {
			add("preview", previewChannel)
			continue
		}
		// A short run may start and end between checks; retain both events.
		add("started", c.NotifyStart...)
		if !now.Before(r.EndsAt) {
			add("ended", c.NotifyEnd...)
		}
	}
	return out, rows.Err()
}
func (s *Store) ClaimAirdropNotification(ctx context.Context, n AirdropNotification) (bool, error) {
	if n.Stage == "preview" {
		// A pending preview can be cancelled or edited during subscriber lookup.
		result, err := s.db.ExecContext(ctx, `UPDATE airdrop_push_log p SET available_at=clock_timestamp()+INTERVAL '2 minutes'
			FROM airdrop_runs r WHERE p.run_id=$1 AND p.stage='preview' AND p.channel=$2
			AND NOT p.sent AND p.available_at<=clock_timestamp() AND r.id=p.run_id
			AND r.starts_at>clock_timestamp() AND r.snapshot=$3::jsonb`, n.Run.ID, n.Channel, n.snapshot)
		if err != nil {
			return false, err
		}
		count, err := result.RowsAffected()
		return count > 0, err
	}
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
