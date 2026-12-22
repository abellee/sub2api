CREATE INDEX CONCURRENTLY IF NOT EXISTS usage_logs_image_overdelivery_idx
    ON usage_logs (created_at DESC, id DESC)
    WHERE requested_image_count > 0 AND image_count > requested_image_count;
