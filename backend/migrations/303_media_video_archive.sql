ALTER TABLE media_generation_files ADD COLUMN IF NOT EXISTS upstream_url TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS media_video_archive_idx ON media_generation_files (task_id,file_id) WHERE upstream_url<>'';
