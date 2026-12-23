-- A single account supplies read-only quotes. An empty selection keeps the pilot admin-only.
CREATE TABLE IF NOT EXISTS domain_service_settings (
    id smallint PRIMARY KEY CHECK (id = 1),
    visibility text NOT NULL DEFAULT 'selected' CHECK (visibility IN ('all','selected')),
    user_ids bigint[] NOT NULL DEFAULT '{}',
    account_id text NOT NULL DEFAULT '',
    token_encrypted text NOT NULL DEFAULT '',
    multiplier numeric(12,4) NOT NULL DEFAULT 1 CHECK (multiplier > 0),
    fee numeric(12,2) NOT NULL DEFAULT 0 CHECK (fee >= 0),
    suffixes text[] NOT NULL DEFAULT '{}'
);
INSERT INTO domain_service_settings (id) VALUES (1) ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS domain_applications (
    id bigserial PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES users(id),
    domain text NOT NULL,
    registration numeric(12,2) NOT NULL CHECK (registration > 0),
    renewal numeric(12,2) NOT NULL CHECK (renewal > 0),
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','purchased','rejected')),
    created_at timestamptz NOT NULL DEFAULT now(),
    reviewed_at timestamptz,
    reviewed_by bigint REFERENCES users(id),
    review_note text NOT NULL DEFAULT '',
    balance_after numeric(20,8)
);
CREATE UNIQUE INDEX IF NOT EXISTS domain_applications_active ON domain_applications(domain) WHERE status <> 'rejected';
CREATE INDEX IF NOT EXISTS domain_applications_user ON domain_applications(user_id,id DESC);
CREATE INDEX IF NOT EXISTS domain_applications_status ON domain_applications(status,id DESC);
