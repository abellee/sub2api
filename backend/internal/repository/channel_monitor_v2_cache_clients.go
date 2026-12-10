package repository

import (
	"context"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const channelMonitorV2ClientSQL = `TRIM(COALESCE(ul.user_agent, ''))`

func (r *channelMonitorV2Repository) GetCacheClients(ctx context.Context, filter service.ChannelMonitorV2Filter, cfg service.ChannelMonitorV2Config) (*service.ChannelMonitorV2CacheClients, error) {
	result := &service.ChannelMonitorV2CacheClients{Items: []service.ChannelMonitorV2CacheClient{}}
	if len(filter.GroupIDs) != 1 || filter.GroupIDs[0] <= 0 {
		return nil, fmt.Errorf("cache client distribution requires one group")
	}
	if channelMonitorV2RestrictedGroupScopeEmpty(filter, cfg) {
		return result, nil
	}
	coverage, err := r.loadCoverage(ctx, filter)
	if err != nil {
		return nil, err
	}
	// Split cache counters only exist in the portion rebuilt since their upgrade.
	if bootstrap := coverage.Bootstrap; bootstrap != nil && bootstrap.Active && bootstrap.CoveredFrom.After(coverage.CoverageStart) {
		coverage.CoverageStart = bootstrap.CoveredFrom
		coverage.CoverageComplete = !coverage.CoverageStart.After(coverage.RequestedStart)
	}
	result.Coverage = *coverage
	filter = channelMonitorV2CommonCoverageFilter(filter, *coverage)
	if !filter.Start.Before(filter.End) {
		return result, nil
	}
	where, args := channelMonitorV2Where(filter, cfg, "m")
	where = strings.NewReplacer("m.bucket_start", "ul.created_at", "m.platform", channelMonitorV2PlatformSQL, "m.group_id", "ul.group_id").Replace(where)
	query := `WITH samples AS (
 SELECT ` + channelMonitorV2ClientSQL + ` AS client,
 CASE WHEN ul.request_type = 1 OR (COALESCE(ul.request_type, 0) = 0 AND ul.stream = FALSE AND ul.openai_ws_mode = FALSE) THEN 'sync'
      WHEN ul.request_type = 2 OR (COALESCE(ul.request_type, 0) = 0 AND ul.stream = TRUE AND ul.openai_ws_mode = FALSE) THEN 'stream' END AS request_type,
 COALESCE(NULLIF(ul.request_id, ''), 'usage:' || ul.id::text) AS request_id,
 ul.input_tokens + ul.cache_creation_tokens + ul.cache_read_tokens AS input_tokens,
 ul.cache_read_tokens AS cached_tokens
 FROM usage_logs ul
 LEFT JOIN groups g ON g.id = ul.group_id
 LEFT JOIN accounts a ON a.id = ul.account_id ` + where + `
 AND ` + usageLogSuccessFilterUL + `
 AND ul.input_tokens + ul.cache_creation_tokens + ul.cache_read_tokens > 0
), clients AS (
 SELECT request_type, client, COUNT(DISTINCT request_id) AS requests, SUM(input_tokens) AS tokens, SUM(cached_tokens) AS cached_tokens
 FROM samples WHERE request_type IS NOT NULL GROUP BY request_type, client
)
SELECT request_type, client,
 (requests::numeric / SUM(requests) OVER (PARTITION BY request_type))::double precision,
 (tokens::numeric / SUM(tokens) OVER (PARTITION BY request_type))::double precision,
 (cached_tokens::numeric / tokens)::double precision
FROM clients ORDER BY request_type, requests DESC, client`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("load cache client distribution: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var item service.ChannelMonitorV2CacheClient
		if err := rows.Scan(&item.RequestType, &item.Client, &item.RequestShare, &item.InputTokenShare, &item.CacheRate); err != nil {
			return nil, err
		}
		result.Items = append(result.Items, item)
	}
	return result, rows.Err()
}
