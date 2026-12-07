CREATE TABLE IF NOT EXISTS user_chat_group_binding_codes (
    user_id bigint PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    code varchar(64) NOT NULL UNIQUE
);

CREATE INDEX IF NOT EXISTS idx_users_chat_group_user_id
    ON users(chat_group_user_id) WHERE deleted_at IS NULL AND chat_group_user_id <> '';
