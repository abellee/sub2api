-- One row per app and release source. Download links are signed on demand.
CREATE TABLE IF NOT EXISTS app_catalog_updates (
    source_key text PRIMARY KEY,
    checked_at timestamptz,
    next_check timestamptz NOT NULL DEFAULT now(),
    lease_until timestamptz,
    lease_id text NOT NULL DEFAULT '',
    error_message text NOT NULL DEFAULT '',
    latest_version text NOT NULL DEFAULT '',
    files jsonb NOT NULL DEFAULT '{}'
);
