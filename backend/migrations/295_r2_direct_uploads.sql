CREATE TABLE IF NOT EXISTS r2_snapshots (
    account_id text PRIMARY KEY,
    buckets jsonb NOT NULL,
    checked_at timestamptz NOT NULL DEFAULT now()
);

-- Upload URLs and storage credentials never enter this table.
CREATE TABLE IF NOT EXISTS r2_uploads (
    id text PRIMARY KEY,
    owner_id text NOT NULL,
    account_id text NOT NULL,
    jurisdiction text NOT NULL,
    bucket text NOT NULL,
    object_key text NOT NULL,
    bytes bigint NOT NULL CHECK (bytes > 0),
    multipart_id text NOT NULL DEFAULT '',
    expires_at timestamptz NOT NULL,
    finished_at timestamptz,
    delete_at timestamptz
);
CREATE INDEX IF NOT EXISTS r2_uploads_account ON r2_uploads(account_id,finished_at);
CREATE INDEX IF NOT EXISTS r2_uploads_expiry ON r2_uploads(expires_at) WHERE finished_at IS NULL;
CREATE INDEX IF NOT EXISTS r2_uploads_cleanup ON r2_uploads(delete_at) WHERE delete_at IS NOT NULL;
