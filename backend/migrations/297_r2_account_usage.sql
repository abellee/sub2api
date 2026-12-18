-- Keep account-only metrics separate from individual bucket measurements.
ALTER TABLE r2_snapshots ADD COLUMN IF NOT EXISTS account_usage jsonb;
