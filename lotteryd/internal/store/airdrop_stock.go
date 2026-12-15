package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"lotteryd/internal/effects"
	"lotteryd/internal/lottery"
)

type AirdropPoolPrize struct {
	ItemID            int64                  `json:"item_id"`
	Name              string                 `json:"name"`
	Quantity          int                    `json:"quantity"`
	TotalQuantity     *int64                 `json:"total_quantity"`
	RemainingQuantity *int64                 `json:"remaining_quantity"`
	CoverAsset        string                 `json:"cover_asset"`
	Description       string                 `json:"description"`
	UseMode           string                 `json:"use_mode"`
	RequiresEvent     bool                   `json:"requires_event"`
	Effect            *ItemGrantEffect       `json:"effect,omitempty"`
	UsageScope        effects.ItemUsageScope `json:"usage_scope"`
}

// Return only the current run's public prize information, without its rules or recipients.
func (s *Store) airdropPrizePool(ctx context.Context, runID int64, c lottery.AirdropConfig) ([]AirdropPoolPrize, error) {
	used := map[int]int64{}
	rows, err := s.db.QueryContext(ctx, `SELECT (result->>'prize_index')::int,count(*) FROM airdrop_claims WHERE run_id=$1 AND (result->>'won')::boolean AND result ? 'prize_index' GROUP BY 1`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var index int
		var count int64
		if err := rows.Scan(&index, &count); err != nil {
			return nil, err
		}
		used[index] = count
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	metadata := map[int64]AirdropPoolPrize{}
	if len(c.Prizes) > 0 {
		placeholders, args := make([]string, len(c.Prizes)), make([]any, len(c.Prizes))
		for i, p := range c.Prizes {
			placeholders[i], args[i] = fmt.Sprintf("$%d", i+1), p.ItemID
		}
		items, err := s.db.QueryContext(ctx, `SELECT i.id,i.cover_asset,i.description,i.use_mode,i.requires_event,i.kind,i.params_json,COALESCE(target.name,''),i.usage_scope FROM items i LEFT JOIN items target ON i.kind='grant_item' AND target.id::text=(i.params_json::jsonb)->>'item_id' WHERE i.id IN (`+strings.Join(placeholders, ",")+`)`, args...)
		if err != nil {
			return nil, err
		}
		defer items.Close()
		for items.Next() {
			var p AirdropPoolPrize
			var kind, params, targetName string
			var scope []byte
			if err := items.Scan(&p.ItemID, &p.CoverAsset, &p.Description, &p.UseMode, &p.RequiresEvent, &kind, &params, &targetName, &scope); err != nil {
				return nil, err
			}
			if err := json.Unmarshal(scope, &p.UsageScope); err != nil {
				return nil, err
			}
			p.Effect, err = itemEffectDetails(kind, params, targetName)
			if err != nil {
				return nil, err
			}
			metadata[p.ItemID] = p
		}
		if err := items.Err(); err != nil {
			return nil, err
		}
	}
	pool := make([]AirdropPoolPrize, 0, len(c.Prizes))
	for i, p := range c.Prizes {
		prize := metadata[p.ItemID]
		prize.ItemID, prize.Name, prize.Quantity = p.ItemID, p.Name, p.Quantity
		if p.PrizeType != "" {
			prize.Quantity = int(p.Value)
			total, remaining := p.Stock*int64(prize.Quantity), max(0, p.Stock-used[i])*int64(prize.Quantity)
			prize.TotalQuantity, prize.RemainingQuantity = &total, &remaining
		}
		pool = append(pool, prize)
	}
	return pool, nil
}

type AirdropStockSummary struct {
	Total     *int64              `json:"total"`
	Remaining *int64              `json:"remaining"`
	Awarded   int64               `json:"awarded"`
	Searches  int64               `json:"searches"`
	Prizes    []AirdropStockPrize `json:"prizes,omitempty"`
}

type AirdropStockPrize struct {
	lottery.AirdropPrize
	RemainingStock int64 `json:"remaining_stock"`
}

const currentAirdropRunSQL = `SELECT id,snapshot,starts_at,ends_at FROM airdrop_runs WHERE config_id=c.id AND day=CASE
 WHEN c.config->>'mode'='once' THEN c.config->>'date'
 ELSE to_char((clock_timestamp() AT TIME ZONE 'Asia/Shanghai') - CASE
 WHEN c.config->>'end_time'<=c.config->>'start_time' AND to_char(clock_timestamp() AT TIME ZONE 'Asia/Shanghai','HH24:MI')<c.config->>'end_time'
 THEN INTERVAL '1 day' ELSE INTERVAL '0 days' END,'YYYY-MM-DD') END`

type AdminAirdrop struct {
	lottery.AirdropConfig
	StockSummary     AirdropStockSummary `json:"stock_summary"`
	ParticipantCount int64               `json:"participant_count"`
	Status           string              `json:"status"`
}

// Stock resets for each scheduled run. Active runs use their saved prize snapshot,
// so editing tomorrow's pool cannot change today's remaining quantities.
func (s *Store) ListAdminAirdrops(ctx context.Context) ([]AdminAirdrop, error) {
	configs, err := s.ListAirdrops(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT c.id,r.snapshot,COALESCE(x.used,'{}'::jsonb),COALESCE(x.awarded,0),r.starts_at,r.ends_at,stats.searches,stats.participants
FROM airdrop_configs c
LEFT JOIN LATERAL (`+currentAirdropRunSQL+`) r ON true
LEFT JOIN LATERAL (
 SELECT count(*) searches,count(DISTINCT user_id) participants FROM airdrop_claims WHERE run_id=r.id
) stats ON true
LEFT JOIN LATERAL (
 SELECT jsonb_object_agg(prize_index,wins) FILTER(WHERE prize_index IS NOT NULL) AS used,SUM(awarded) AS awarded
 FROM (SELECT result->>'prize_index' AS prize_index,COUNT(*) AS wins,SUM((result->>'quantity')::bigint) AS awarded
 FROM airdrop_claims WHERE run_id=r.id AND (result->>'won')::boolean GROUP BY 1) counts
) x ON true
WHERE NOT c.deleted`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type stockState struct {
		snapshot         []byte
		used             map[string]int64
		awarded          int64
		startsAt         *time.Time
		endsAt           *time.Time
		searches         int64
		participantCount int64
	}
	states := make(map[int64]stockState, len(configs))
	for rows.Next() {
		var id int64
		var raw []byte
		var state stockState
		if err = rows.Scan(&id, &state.snapshot, &raw, &state.awarded, &state.startsAt, &state.endsAt, &state.searches, &state.participantCount); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &state.used); err != nil {
			return nil, err
		}
		states[id] = state
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	out := make([]AdminAirdrop, 0, len(configs))
	for _, config := range configs {
		state := states[config.ID]
		pool := config
		if len(state.snapshot) > 0 {
			if err = json.Unmarshal(state.snapshot, &pool); err != nil {
				return nil, err
			}
		}
		summary := AirdropStockSummary{Awarded: state.awarded, Searches: state.searches}
		if len(pool.Prizes) > 0 && pool.Prizes[0].PrizeType != "" {
			var total, remaining int64
			for i, prize := range pool.Prizes {
				quantity := int64(prize.Value)
				left := max(0, prize.Stock-state.used[strconv.Itoa(i)])
				summary.Prizes = append(summary.Prizes, AirdropStockPrize{AirdropPrize: prize, RemainingStock: left})
				total += prize.Stock * quantity
				remaining += left * quantity
			}
			summary.Total, summary.Remaining = &total, &remaining
		}
		out = append(out, AdminAirdrop{AirdropConfig: config, StockSummary: summary, ParticipantCount: state.participantCount, Status: adminAirdropStatus(config, state.startsAt, state.endsAt, time.Now())})
	}
	return out, nil
}

func adminAirdropStatus(c lottery.AirdropConfig, start, end *time.Time, now time.Time) string {
	if !c.Enabled {
		return "disabled"
	}
	if start == nil || end == nil {
		day := now.In(lottery.Beijing())
		if c.Mode == "once" {
			day, _ = time.ParseInLocation("2006-01-02", c.Date, lottery.Beijing())
		} else if c.EndTime <= c.StartTime && day.Format("15:04") < c.EndTime {
			day = day.AddDate(0, 0, -1)
		}
		_, windowEnd := c.Window(day)
		if !now.Before(windowEnd) {
			return "ended"
		}
		return "pending"
	}
	if now.Before(*start) {
		return "pending"
	}
	if !now.Before(*end) {
		return "ended"
	}
	return "active"
}
