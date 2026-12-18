ALTER TABLE r2_uploads ADD COLUMN IF NOT EXISTS retry_at timestamptz;

CREATE INDEX IF NOT EXISTS r2_uploads_due ON r2_uploads
    ((COALESCE(retry_at, CASE WHEN finished_at IS NULL THEN expires_at ELSE delete_at END)));

CREATE INDEX IF NOT EXISTS r2_uploads_accounting ON r2_uploads(finished_at)
    WHERE delete_at IS NULL AND finished_at IS NOT NULL;
