CREATE TABLE IF NOT EXISTS ember_pool (
    id smallint PRIMARY KEY CHECK (id = 1),
    balance numeric(28,8) NOT NULL DEFAULT 0 CHECK (balance >= 0)
);
INSERT INTO ember_pool(id) VALUES (1) ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS ember_snapshots (
    day date PRIMARY KEY,
    counted_at timestamptz NOT NULL DEFAULT now(),
    total bigint NOT NULL DEFAULT 0,
    amount numeric(28,8) NOT NULL DEFAULT 0,
    recovered_at timestamptz,
    operator_id bigint,
    recovered_count bigint NOT NULL DEFAULT 0,
    recovered_amount numeric(28,8) NOT NULL DEFAULT 0,
    CHECK (recovered_amount BETWEEN 0 AND amount)
);
CREATE TABLE IF NOT EXISTS ember_snapshot_users (
    day date NOT NULL REFERENCES ember_snapshots(day),
    user_id bigint NOT NULL,
    amount numeric(20,8) NOT NULL CHECK (amount > 0),
    account_balance numeric(20,8) NOT NULL,
    recovered boolean NOT NULL DEFAULT false,
    PRIMARY KEY (day, user_id)
);
CREATE INDEX IF NOT EXISTS ember_users_page ON ember_snapshot_users(day, amount DESC, user_id);
CREATE INDEX IF NOT EXISTS ember_recovered_users ON ember_snapshot_users(user_id, day DESC) WHERE recovered;

-- Keep receipts independent of the deletable balance-history records.
CREATE TABLE IF NOT EXISTS ember_payouts (
    winner_id bigint PRIMARY KEY,
    activity_id bigint NOT NULL,
    user_id bigint NOT NULL,
    amount numeric(20,8) NOT NULL CHECK (amount > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);
