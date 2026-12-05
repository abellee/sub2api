CREATE TABLE IF NOT EXISTS user_affiliate_verified_identities (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    identity_hash VARCHAR(64) NOT NULL,
    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, identity_hash)
);

CREATE INDEX IF NOT EXISTS idx_affiliate_verified_identity_hash
ON user_affiliate_verified_identities(identity_hash);

CREATE OR REPLACE FUNCTION affiliate_verified_identity_hash(provider_type TEXT, provider_key TEXT, provider_subject TEXT)
RETURNS TEXT LANGUAGE SQL IMMUTABLE STRICT AS $$
    SELECT encode(sha256(convert_to(jsonb_build_array(provider_type, provider_key, provider_subject)::text, 'UTF8')), 'hex');
$$;

-- Canonical external identities come from completed server-side OAuth bindings.
-- Email bootstrap also marks unverified addresses as verified, so exclude email.
INSERT INTO user_affiliate_verified_identities (user_id, identity_hash)
SELECT user_id, affiliate_verified_identity_hash(provider_type, provider_key, provider_subject)
FROM auth_identities
WHERE provider_type IN ('github','google','linuxdo','oidc','wechat','dingtalk')
  AND provider_key <> '' AND provider_subject <> ''
ON CONFLICT (user_id, identity_hash) DO NOTHING;

CREATE OR REPLACE FUNCTION remember_affiliate_verified_identity()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP <> 'INSERT' THEN
        INSERT INTO user_affiliate_verified_identities (user_id, identity_hash)
        SELECT OLD.user_id, affiliate_verified_identity_hash(OLD.provider_type, OLD.provider_key, OLD.provider_subject)
        WHERE OLD.provider_type IN ('github','google','linuxdo','oidc','wechat','dingtalk')
          AND OLD.provider_key <> '' AND OLD.provider_subject <> ''
          -- User deletion cascades here; do not recreate evidence for a deleted user.
          AND EXISTS (SELECT 1 FROM users WHERE id = OLD.user_id)
        ON CONFLICT (user_id, identity_hash) DO NOTHING;
    END IF;
    IF TG_OP <> 'DELETE' THEN
        INSERT INTO user_affiliate_verified_identities (user_id, identity_hash)
        SELECT NEW.user_id, affiliate_verified_identity_hash(NEW.provider_type, NEW.provider_key, NEW.provider_subject)
        WHERE NEW.provider_type IN ('github','google','linuxdo','oidc','wechat','dingtalk')
          AND NEW.provider_key <> '' AND NEW.provider_subject <> ''
        ON CONFLICT (user_id, identity_hash) DO NOTHING;
    END IF;
    RETURN NULL;
END;
$$;

DROP TRIGGER IF EXISTS trg_affiliate_verified_identity ON auth_identities;
CREATE TRIGGER trg_affiliate_verified_identity
AFTER INSERT OR UPDATE OR DELETE ON auth_identities
FOR EACH ROW EXECUTE FUNCTION remember_affiliate_verified_identity();
