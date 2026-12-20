-- 只修正旧版网关误判的本地 429。按实际改动的日志调整已生成的汇总，重复执行不会重复扣减。
BEGIN;
SET LOCAL lock_timeout = '2s';
SET LOCAL statement_timeout = '30s';
SET LOCAL TIME ZONE 'UTC';
CREATE TEMP TABLE inflight_corrections ON COMMIT DROP AS
WITH changed AS (
    UPDATE ops_error_logs SET is_business_limited = true, error_phase = 'request',
        error_type = 'billing_error', error_owner = 'client', severity = 'P3',
        error_source = CASE WHEN error_source = 'mcp' THEN 'mcp' ELSE 'client_request' END
    WHERE created_at >= TIMESTAMPTZ '2026-12-20 00:00:00+08' -- 首次上线日期
      AND status_code = 429 AND NOT is_business_limited
      AND error_owner = 'platform' AND error_source IN ('gateway', 'mcp')
      AND error_phase = 'internal' AND error_type = 'api_error'
      AND account_id IS NULL AND upstream_status_code IS NULL
      AND upstream_errors IS NULL AND upstream_error_message IS NULL AND upstream_error_detail IS NULL
      AND error_message = 'Balance is reserved by pending requests. Please retry after they finish.'
    RETURNING id, created_at, platform, group_id, is_count_tokens
)
SELECT date_trunc('minute', c.created_at) AS minute_start,
       COALESCE(c.platform, 'unknown') AS platform, c.group_id,
       count(*) AS limited, count(*) FILTER (WHERE e.is_sla_sample) AS sla
FROM changed c JOIN ops_error_log_metrics e ON e.id = c.id
WHERE NOT c.is_count_tokens
GROUP BY 1, 2, 3;

-- 分钟快照的时间戳为窗口结束时间，当前采集器只写全站一分钟快照。
WITH minutes AS (
    SELECT minute_start + interval '1 minute' AS window_end, sum(limited) AS limited, sum(sla) AS sla
    FROM inflight_corrections GROUP BY 1
)
UPDATE ops_system_metrics m SET business_limited_count = m.business_limited_count + c.limited,
    error_count_sla = m.error_count_sla - c.sla
FROM minutes c WHERE m.created_at = c.window_end AND m.window_minutes = 1
    AND m.platform IS NULL AND m.group_id IS NULL;

-- 小时和日期按 UTC 划分，同步全站、平台、分组三种统计。
CREATE TEMP TABLE inflight_hours ON COMMIT DROP AS
SELECT date_trunc('hour', minute_start) AS bucket_start, platform, group_id,
       sum(limited) AS limited, sum(sla) AS sla
FROM inflight_corrections
GROUP BY 1, GROUPING SETS ((), (platform), (platform, group_id))
HAVING GROUPING(group_id) = 1 OR group_id IS NOT NULL;

UPDATE ops_metrics_hourly h SET business_limited_count = h.business_limited_count + c.limited,
    error_count_sla = h.error_count_sla - c.sla, computed_at = now()
FROM inflight_hours c WHERE h.bucket_start = c.bucket_start
  AND h.platform IS NOT DISTINCT FROM c.platform AND h.group_id IS NOT DISTINCT FROM c.group_id;

WITH days AS (
    SELECT bucket_start::date AS bucket_date, platform, group_id, sum(limited) AS limited, sum(sla) AS sla
    FROM inflight_hours GROUP BY 1,2,3
)
UPDATE ops_metrics_daily d SET business_limited_count = d.business_limited_count + c.limited,
    error_count_sla = d.error_count_sla - c.sla, computed_at = now()
FROM days c WHERE d.bucket_date = c.bucket_date
  AND d.platform IS NOT DISTINCT FROM c.platform AND d.group_id IS NOT DISTINCT FROM c.group_id;

SELECT COALESCE(sum(limited), 0) AS classified, COALESCE(sum(sla), 0) AS removed_from_sla FROM inflight_corrections;
COMMIT;
