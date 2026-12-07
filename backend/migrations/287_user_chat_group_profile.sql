ALTER TABLE users
    ADD COLUMN IF NOT EXISTS chat_group_user_id varchar(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS chat_group_joined_at timestamptz,
    ADD COLUMN IF NOT EXISTS chat_group_left_at timestamptz,
    ADD COLUMN IF NOT EXISTS chat_group_bound_at timestamptz;
