package service

import (
	"context"
	"log/slog"
	"time"

	q "github.com/Wei-Shaw/sub2api/internal/qualityd"
	"github.com/lib/pq"
)

// Compare numeric sums in PostgreSQL before converting display amounts to floats.
// The account statistics price and multiplier are snapshots on each usage record.
const monitorLossSQL = `WITH windows AS (
 SELECT * FROM unnest($1::bigint[], $2::bigint[], $3::bigint[]) WITH ORDINALITY AS w(group_id, start_at, end_at, idx)
), totals AS (
 SELECT idx, account_id, count(*) AS requests, sum(actual_cost) AS revenue,
        sum(coalesce(account_stats_cost, total_cost) * coalesce(account_rate_multiplier, 1)) AS cost
 FROM windows JOIN account_groups USING (group_id) JOIN usage_logs u USING (group_id, account_id)
 JOIN accounts a ON a.id=u.account_id AND a.schedulable AND a.status='active' AND a.deleted_at IS NULL
 WHERE u.created_at >= to_timestamp(start_at) AND u.created_at < to_timestamp(end_at)
 GROUP BY idx, account_id
)
SELECT idx, account_id, requests, revenue, cost, cost - revenue AS difference
FROM totals WHERE cost > revenue ORDER BY idx, difference DESC, account_id`

func (b *QualityBridge) readLosses(ctx context.Context, requests []q.LossRequest) ([]q.LossReport, error) {
	reports := make([]q.LossReport, len(requests))
	var groups, starts, ends []int64
	for i, req := range requests {
		reports[i].LossRequest = req
		groups = append(groups, req.Group)
		starts = append(starts, req.Through-int64(req.Policy.Minutes)*60)
		ends = append(ends, req.Through)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	rows, err := b.db.QueryContext(ctx, monitorLossSQL, pq.Array(groups), pq.Array(starts), pq.Array(ends))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var index int
		var a q.AccountLoss
		if err := rows.Scan(&index, &a.Account, &a.Requests, &a.Revenue, &a.Cost, &a.Difference); err != nil {
			return nil, err
		}
		report := &reports[index-1]
		report.Accounts = append(report.Accounts, a)
	}
	return reports, rows.Err()
}

func (b *QualityBridge) collectLosses(ctx context.Context, requests []q.LossRequest) {
	reports, err := b.readLosses(ctx, requests)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		slog.Warn("quality loss check failed", "error", err)
		reports = make([]q.LossReport, len(requests))
		for i, req := range requests {
			reports[i] = q.LossReport{LossRequest: req, Failed: true}
		}
	}
	if err := b.call(ctx, "monitor-losses", reports, nil); err != nil && ctx.Err() == nil {
		slog.Warn("quality loss report failed", "error", err)
	}
}
