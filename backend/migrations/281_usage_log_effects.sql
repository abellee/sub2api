CREATE TABLE usage_log_effects (
    effect_id TEXT PRIMARY KEY,
    usage_log_id BIGINT NOT NULL REFERENCES usage_logs(id) ON DELETE CASCADE,
    payload JSONB NOT NULL CHECK (jsonb_typeof(payload) = 'object'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX usage_log_effects_log_id_idx ON usage_log_effects (usage_log_id, created_at, effect_id);
