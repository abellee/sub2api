-- Zero means the request count was not recorded. Do not infer it from historical outputs.
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS requested_image_count bigint NOT NULL DEFAULT 0;
