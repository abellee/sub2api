-- Generation duration alone cannot reconstruct historical charges that included reference video.
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS billed_video_seconds double precision;
