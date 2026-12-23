-- Leave historical bills unchanged. Older writers capped charges at the requested count.
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS billed_image_count bigint;
