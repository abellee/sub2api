-- 在本地 PostgreSQL 测试库执行 psql -X -f deploy/tests/inflight-balance-sla.sql
\set ON_ERROR_STOP on
SELECT 'inflight_test_' || pg_backend_pid() AS test_schema \gset
CREATE SCHEMA :test_schema;
SET search_path TO :test_schema;
CREATE TEMP TABLE ops_error_logs (
    id bigserial PRIMARY KEY, created_at timestamptz DEFAULT '2026-12-20 04:02:01+08',
    platform text DEFAULT 'openai', group_id bigint DEFAULT 27, is_count_tokens boolean DEFAULT false,
    status_code int DEFAULT 429, is_business_limited boolean DEFAULT false,
    error_owner text DEFAULT 'platform', error_source text DEFAULT 'gateway', error_type text DEFAULT 'api_error',
    error_phase text DEFAULT 'internal', severity text DEFAULT 'P1', account_id bigint,
    upstream_status_code int, upstream_errors jsonb, upstream_error_message text, upstream_error_detail text,
    error_message text DEFAULT 'Balance is reserved by pending requests. Please retry after they finish.'
);
CREATE TEMP VIEW ops_error_log_metrics AS SELECT *, true AS is_sla_sample FROM ops_error_logs;
CREATE TEMP TABLE ops_system_metrics (created_at timestamptz, window_minutes int, platform text, group_id bigint,
    business_limited_count bigint, error_count_sla bigint);
CREATE TEMP TABLE ops_metrics_hourly (bucket_start timestamptz, platform text, group_id bigint,
    business_limited_count bigint, error_count_sla bigint, computed_at timestamptz);
CREATE TEMP TABLE ops_metrics_daily (bucket_date date, platform text, group_id bigint,
    business_limited_count bigint, error_count_sla bigint, computed_at timestamptz);
INSERT INTO ops_error_logs DEFAULT VALUES;
INSERT INTO ops_error_logs(error_source) VALUES ('mcp');
INSERT INTO ops_error_logs(upstream_status_code) VALUES (429);
INSERT INTO ops_error_logs(error_message) VALUES ('Too many requests');
INSERT INTO ops_system_metrics VALUES ('2026-12-20 04:03+08',1,NULL,NULL,0,4);
INSERT INTO ops_metrics_hourly SELECT '2026-12-19 20:00+00', p, g, 0, 4, now()
    FROM (VALUES (NULL,NULL),('openai',NULL),('openai',27)) dim(p,g);
INSERT INTO ops_metrics_daily SELECT '2026-12-19', platform, group_id, 0, 4, now() FROM ops_metrics_hourly;
\ir ../ops/inflight-balance-legacy.sql
\ir ../ops/inflight-balance-backfill.sql
\ir ../ops/inflight-balance-backfill.sql
INSERT INTO ops_error_logs DEFAULT VALUES;
INSERT INTO ops_error_logs(account_id) VALUES (2);
DO $$
BEGIN
    ASSERT (SELECT array_agg(id ORDER BY id) FROM ops_error_logs WHERE is_business_limited AND error_type='billing_error') = ARRAY[1,2,5]::bigint[];
    ASSERT (SELECT error_source = 'mcp' FROM ops_error_logs WHERE id=2);
    ASSERT (SELECT count(*) FROM ops_error_logs) = 6;
    ASSERT (SELECT bool_and(error_count_sla=2 AND business_limited_count=2) FROM ops_system_metrics);
    ASSERT (SELECT bool_and(error_count_sla=2 AND business_limited_count=2) FROM ops_metrics_hourly);
    ASSERT (SELECT bool_and(error_count_sla=2 AND business_limited_count=2) FROM ops_metrics_daily);
END $$;
DROP SCHEMA :test_schema CASCADE;
