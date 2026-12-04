-- Financial dedup survives usage-log retention. Never cascade or purge with usage logs.
CREATE TABLE usage_credit_settlements (
 effect_id TEXT PRIMARY KEY,
 user_id BIGINT NOT NULL,
 api_key_id BIGINT NOT NULL,
 request_id TEXT NOT NULL,
 payload JSONB NOT NULL,
 group_id BIGINT NOT NULL DEFAULT 0,
 subscription_bill BOOLEAN NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 UNIQUE(user_id,api_key_id,request_id)
);

-- Retry old-bucket dashboard refresh even when effects settle after the lookback window.
CREATE TABLE usage_credit_dirty_hours (bucket_start TIMESTAMPTZ PRIMARY KEY);
