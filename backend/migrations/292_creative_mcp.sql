CREATE TABLE IF NOT EXISTS creative_mcp_config (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    version bigint NOT NULL DEFAULT 1,
    config jsonb NOT NULL
);
-- A marker, not a bearer credential. The existing unique key index serializes first use.
CREATE TABLE IF NOT EXISTS creative_mcp_jobs (
    grant_id varchar(43) NOT NULL REFERENCES mcp_oauth_grants(id) ON DELETE CASCADE,
    operation_id varchar(96) NOT NULL,
    fingerprint text NOT NULL,
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind text NOT NULL,
    model text NOT NULL,
    spec text NOT NULL,
    config_version bigint NOT NULL,
    group_id bigint,
    key_id bigint,
    schema_id text,
    task_id text,
    status text NOT NULL DEFAULT 'submitting',
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (grant_id, operation_id)
);
CREATE INDEX IF NOT EXISTS creative_mcp_history ON creative_mcp_jobs(user_id,created_at DESC);
CREATE INDEX IF NOT EXISTS creative_mcp_recent ON creative_mcp_jobs(grant_id,created_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS creative_mcp_task ON creative_mcp_jobs(grant_id,task_id) WHERE task_id IS NOT NULL;
CREATE TABLE IF NOT EXISTS creative_mcp_uploads (
    id text PRIMARY KEY,
    grant_id varchar(43) NOT NULL REFERENCES mcp_oauth_grants(id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL DEFAULT now()+interval '30 minutes'
);
CREATE INDEX IF NOT EXISTS creative_mcp_upload_expiry ON creative_mcp_uploads(expires_at);

CREATE TABLE IF NOT EXISTS creative_mcp_preferences (
    user_id bigint PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    version bigint NOT NULL DEFAULT 1,
    preferences jsonb NOT NULL
);
ALTER TABLE creative_mcp_jobs ADD COLUMN IF NOT EXISTS group_alias text NOT NULL DEFAULT '';
ALTER TABLE creative_mcp_jobs ADD COLUMN IF NOT EXISTS group_name text NOT NULL DEFAULT '';
