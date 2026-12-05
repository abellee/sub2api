ALTER TABLE user_affiliates ADD COLUMN IF NOT EXISTS bound_at TIMESTAMPTZ;
ALTER TABLE user_affiliates ADD COLUMN IF NOT EXISTS ever_bound BOOLEAN NOT NULL DEFAULT FALSE;
UPDATE user_affiliates SET bound_at = created_at, ever_bound = TRUE
WHERE inviter_id IS NOT NULL AND bound_at IS NULL AND ever_bound = FALSE;

CREATE TABLE IF NOT EXISTS user_affiliate_identities (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_hash VARCHAR(64) NOT NULL,
    fingerprint_hash VARCHAR(64) NOT NULL DEFAULT '',
    ip_hash VARCHAR(64) NOT NULL DEFAULT '',
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, device_hash, fingerprint_hash, ip_hash)
);
CREATE INDEX IF NOT EXISTS idx_affiliate_identity_device ON user_affiliate_identities(device_hash, last_seen_at);
CREATE INDEX IF NOT EXISTS idx_affiliate_identity_fingerprint_ip ON user_affiliate_identities(fingerprint_hash, ip_hash, last_seen_at)
    WHERE fingerprint_hash <> '' AND ip_hash <> '';

CREATE TABLE IF NOT EXISTS user_affiliate_relationship_logs (
    id BIGSERIAL PRIMARY KEY,
    invitee_id BIGINT NOT NULL,
    inviter_id BIGINT NOT NULL,
    action VARCHAR(16) NOT NULL,
    reason VARCHAR(64) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_affiliate_relationship_logs_invitee ON user_affiliate_relationship_logs(invitee_id, created_at);
