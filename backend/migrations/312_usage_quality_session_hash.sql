-- Fallback for cache monitoring only when there is no explicit session header.
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS quality_session_hash text;
