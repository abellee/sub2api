package store

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"lotteryd/internal/lottery"
)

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
	StockSummary AirdropStockSummary `json:"stock_summary"`
	Status       string              `json:"status"`
}

// Stock resets for each scheduled run. Active runs use their saved prize snapshot,
// so editing tomorrow's pool cannot change today's remaining quantities.
func (s *Store) ListAdminAirdrops(ctx context.Context) ([]AdminAirdrop, error) {
	configs, err := s.ListAirdrops(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT c.id,r.snapshot,COALESCE(x.used,'{}'::jsonb),COALESCE(x.awarded,0),r.starts_at,r.ends_at,(SELECT count(*) FROM airdrop_claims WHERE run_id=r.id)
FROM airdrop_configs c
LEFT JOIN LATERAL (`+currentAirdropRunSQL+`) r ON true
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
		snapshot []byte
		used     map[string]int64
		awarded  int64
		startsAt *time.Time
		endsAt   *time.Time
		searches int64
	}
	states := make(map[int64]stockState, len(configs))
	for rows.Next() {
		var id int64
		var raw []byte
		var state stockState
		if err = rows.Scan(&id, &state.snapshot, &raw, &state.awarded, &state.startsAt, &state.endsAt, &state.searches); err != nil {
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
		out = append(out, AdminAirdrop{AirdropConfig: config, StockSummary: summary, Status: adminAirdropStatus(config, state.startsAt, state.endsAt, time.Now())})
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
