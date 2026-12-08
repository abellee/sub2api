ALTER TABLE groups ADD COLUMN IF NOT EXISTS anthropic_temperature_compat JSONB NOT NULL DEFAULT '{"enabled":false,"temperature":1}';
COMMENT ON COLUMN groups.anthropic_temperature_compat IS 'Anthropic temperature compatibility: enabled, temperature';
