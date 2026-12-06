package store

import (
	"context"
	"encoding/json"
	"strconv"

	"lotteryd/internal/lottery"
)

type AirdropStockSummary struct {
	Total     *int64              `json:"total"`
	Remaining *int64              `json:"remaining"`
	Awarded   int64               `json:"awarded"`
	Prizes    []AirdropStockPrize `json:"prizes,omitempty"`
}

type AirdropStockPrize struct {
	lottery.AirdropPrize
	RemainingStock int64 `json:"remaining_stock"`
}

const currentAirdropRunSQL = `SELECT id,snapshot FROM airdrop_runs WHERE config_id=c.id AND day=CASE
 WHEN c.config->>'mode'='once' THEN c.config->>'date'
 ELSE to_char((clock_timestamp() AT TIME ZONE 'Asia/Shanghai') - CASE
 WHEN c.config->>'end_time'<=c.config->>'start_time' AND to_char(clock_timestamp() AT TIME ZONE 'Asia/Shanghai','HH24:MI')<c.config->>'end_time'
 THEN INTERVAL '1 day' ELSE INTERVAL '0 days' END,'YYYY-MM-DD') END`

type AdminAirdrop struct {
	lottery.AirdropConfig
	StockSummary AirdropStockSummary `json:"stock_summary"`
}

// Stock resets for each scheduled run. Active runs use their saved prize snapshot,
// so editing tomorrow's pool cannot change today's remaining quantities.
func (s *Store) ListAdminAirdrops(ctx context.Context) ([]AdminAirdrop, error) {
	configs, err := s.ListAirdrops(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT c.id,r.snapshot,COALESCE(x.used,'{}'::jsonb),COALESCE(x.awarded,0)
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
	}
	states := make(map[int64]stockState, len(configs))
	for rows.Next() {
		var id int64
		var raw []byte
		var state stockState
		if err = rows.Scan(&id, &state.snapshot, &raw, &state.awarded); err != nil {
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
		summary := AirdropStockSummary{Awarded: state.awarded}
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
		out = append(out, AdminAirdrop{AirdropConfig: config, StockSummary: summary})
	}
	return out, nil
}
