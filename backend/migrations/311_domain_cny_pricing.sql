-- Zero keeps existing USD quotes and requests in their original currency.
ALTER TABLE domain_service_settings
    ADD COLUMN IF NOT EXISTS usd_to_cny_rate numeric(11,6) NOT NULL DEFAULT 0 CHECK (usd_to_cny_rate BETWEEN 0 AND 10000),
    ADD COLUMN IF NOT EXISTS round_up boolean NOT NULL DEFAULT false;

-- Registration is the final balance debit. Never convert an existing request again.
ALTER TABLE domain_applications
    ADD COLUMN IF NOT EXISTS usd_to_cny_rate numeric(11,6) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS round_up boolean NOT NULL DEFAULT false;
