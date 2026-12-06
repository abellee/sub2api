-- Keep financial dedup even if event or balance-history records are removed.
CREATE TABLE IF NOT EXISTS item_balance_settlements (
    effect_id TEXT PRIMARY KEY,
    payload JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
