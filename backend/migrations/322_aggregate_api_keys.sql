ALTER TABLE api_keys ADD COLUMN IF NOT EXISTS aggregate_config JSONB;
