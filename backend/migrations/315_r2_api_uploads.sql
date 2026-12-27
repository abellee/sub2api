ALTER TABLE r2_uploads ADD COLUMN IF NOT EXISTS api_user_id bigint;
CREATE INDEX IF NOT EXISTS r2_uploads_api_user ON r2_uploads (api_user_id) WHERE api_user_id IS NOT NULL;

-- Cancelling an upload releases space but must not refund its rate limit.
CREATE TABLE IF NOT EXISTS r2_api_upload_issues (
    user_id bigint NOT NULL,
    issued_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX IF NOT EXISTS r2_api_upload_issues_user ON r2_api_upload_issues (user_id, issued_at);
