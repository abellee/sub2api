CREATE TABLE IF NOT EXISTS monitor_configs (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('servers', 'upstreams')),
    revision BIGINT NOT NULL,
    ciphertext TEXT NOT NULL,
    PRIMARY KEY (user_id, kind)
);
