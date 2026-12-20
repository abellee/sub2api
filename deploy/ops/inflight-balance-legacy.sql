-- 旧网关滚动升级期间使用。全部网关已按 billing_error 写入后可移除：
-- DROP TRIGGER ops_legacy_inflight_balance ON ops_error_logs;
-- DROP FUNCTION ops_legacy_inflight_balance();
BEGIN;
SET LOCAL lock_timeout = '1s';
CREATE OR REPLACE FUNCTION ops_legacy_inflight_balance() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.is_business_limited := true;
    NEW.error_phase := 'request';
    NEW.error_type := 'billing_error';
    NEW.error_owner := 'client';
    IF NEW.error_source = 'gateway' THEN NEW.error_source := 'client_request'; END IF;
    NEW.severity := 'P3';
    RETURN NEW;
END;
$$;
CREATE OR REPLACE TRIGGER ops_legacy_inflight_balance BEFORE INSERT ON ops_error_logs
FOR EACH ROW WHEN (
    NEW.status_code = 429 AND NOT NEW.is_business_limited
    AND NEW.error_owner = 'platform' AND NEW.error_source IN ('gateway', 'mcp')
    AND NEW.error_phase = 'internal' AND NEW.error_type = 'api_error'
    AND NEW.account_id IS NULL AND NEW.upstream_status_code IS NULL
    AND NEW.upstream_errors IS NULL AND NEW.upstream_error_message IS NULL AND NEW.upstream_error_detail IS NULL
    AND NEW.error_message = 'Balance is reserved by pending requests. Please retry after they finish.'
) EXECUTE FUNCTION ops_legacy_inflight_balance();
COMMIT;
