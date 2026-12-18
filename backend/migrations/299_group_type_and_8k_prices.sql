ALTER TABLE groups
    ADD COLUMN IF NOT EXISTS group_type VARCHAR(16) NOT NULL DEFAULT 'chat',
    ADD COLUMN IF NOT EXISTS group_billing_unit VARCHAR(16) NOT NULL DEFAULT 'usage',
    ADD COLUMN IF NOT EXISTS image_price_8k DECIMAL(20,8),
    ADD COLUMN IF NOT EXISTS video_price_8k DECIMAL(20,8);

ALTER TABLE groups DROP CONSTRAINT IF EXISTS groups_type_billing_unit_check;
ALTER TABLE groups ADD CONSTRAINT groups_type_billing_unit_check CHECK (
    (group_type = 'chat' AND group_billing_unit IN ('request', 'usage')) OR
    (group_type = 'image' AND group_billing_unit IN ('image', 'token')) OR
    (group_type = 'video' AND group_billing_unit IN ('video', 'token', 'second'))
);

COMMENT ON COLUMN groups.image_price_8k IS '8K 图片单价 (USD/张)，未配置时沿用 4K';
COMMENT ON COLUMN groups.video_price_8k IS '8K 视频单价 (USD/秒)';
COMMENT ON COLUMN usage_logs.video_resolution IS '计费用视频分辨率 480p/720p/1080p/8k';

-- Keep the existing exemptions for video rows, including token-billed videos.
ALTER TABLE usage_logs
    DROP CONSTRAINT IF EXISTS usage_logs_image_billing_size_check,
    ADD CONSTRAINT usage_logs_image_billing_size_check CHECK (
        image_count <= 0
        OR billing_mode = 'video'
        OR COALESCE(video_count, 0) > 0
        OR (image_size IS NOT NULL AND image_size IN ('1K', '2K', '4K', '8K', 'mixed'))
    ) NOT VALID;
