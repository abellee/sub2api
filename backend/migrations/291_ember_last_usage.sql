-- NULL 精度表示旧批次未记录使用时间，不能据此推断从未使用。
ALTER TABLE ember_snapshot_users
    ADD COLUMN IF NOT EXISTS last_used_at timestamptz,
    ADD COLUMN IF NOT EXISTS last_used_precision text;
