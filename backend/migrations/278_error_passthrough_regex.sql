ALTER TABLE error_passthrough_rules
    ADD COLUMN IF NOT EXISTS regex_patterns JSONB DEFAULT '[]';
