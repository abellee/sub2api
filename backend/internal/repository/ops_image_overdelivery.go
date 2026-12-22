package repository

import (
	"context"
	"encoding/json"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Keep account totals and the current page in the same snapshot. Account totals
// cover the full time window so the operator can switch accounts without clearing filters.
// Per-token output has no per-image cost. Never attribute search fees to extra images.
const imageOverdeliveryQuery = `
WITH outputs AS (
 SELECT u.id, u.created_at, u.user_id, COALESCE(u.request_id,'') AS request_id,
        u.group_id, u.account_id, COALESCE(NULLIF(u.requested_model,''),u.model) AS model,
        u.requested_image_count AS requested, u.image_count AS returned,
        u.image_count - u.requested_image_count AS excess,
        CASE WHEN u.billing_mode IN ('image','per_request') THEN u.requested_image_count END AS billed,
        CASE WHEN u.billing_mode IN ('image','per_request') AND COALESCE(u.search_cost,0)=0 THEN
          COALESCE(u.account_stats_cost,u.total_cost) * COALESCE(u.account_rate_multiplier,1)
          * (u.image_count-u.requested_image_count) / u.image_count END AS estimated_cost
 FROM usage_logs u
 WHERE u.requested_image_count > 0 AND u.image_count > u.requested_image_count
   AND u.created_at >= $1 AND u.created_at < $2
   AND ($3::bigint IS NULL OR u.group_id=$3)
   AND ($4::text='' OR EXISTS (SELECT 1 FROM accounts a WHERE a.id=u.account_id AND a.platform=$4))
), totals AS (
 SELECT account_id, count(*) AS requests, sum(excess) AS excess,
        CASE WHEN count(estimated_cost)=count(*) THEN sum(estimated_cost) END AS estimated_cost
 FROM outputs GROUP BY account_id
), summary AS (
 SELECT t.*, COALESCE(a.name,'') AS name FROM totals t LEFT JOIN accounts a ON a.id=t.account_id
), details AS (
 SELECT * FROM outputs WHERE $5::bigint IS NULL OR account_id=$5
 ORDER BY created_at DESC, id DESC LIMIT $6 OFFSET $7
)
SELECT json_build_object(
 'accounts', COALESCE((SELECT json_agg(s ORDER BY requests DESC, account_id) FROM summary s),'[]'),
 'items', COALESCE((SELECT json_agg(d ORDER BY created_at DESC, id DESC) FROM details d),'[]')
)`

func (r *opsRepository) ListImageOverdeliveries(ctx context.Context, f *service.OpsErrorLogFilter) (*service.ImageOverdeliveryList, error) {
	var raw []byte
	if err := r.db.QueryRowContext(ctx, imageOverdeliveryQuery, f.StartTime, f.EndTime, f.GroupID, f.Platform, f.AccountID, f.PageSize, (f.Page-1)*f.PageSize).Scan(&raw); err != nil {
		return nil, err
	}
	var result service.ImageOverdeliveryList
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	return &result, nil
}
