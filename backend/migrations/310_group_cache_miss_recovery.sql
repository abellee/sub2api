ALTER TABLE groups
    ADD COLUMN cache_miss_recovery_rate DOUBLE PRECISION NOT NULL DEFAULT 80 CHECK (cache_miss_recovery_rate > 0 AND cache_miss_recovery_rate <= 100),
    ADD COLUMN cache_miss_recovery_requests BIGINT NOT NULL DEFAULT 3 CHECK (cache_miss_recovery_requests > 0);

-- A streak measured under old recovery settings cannot release an isolated user.
CREATE FUNCTION reset_cache_miss_recovery() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    UPDATE sync_isolation_windows SET state = state - 'cache_miss_recovery_count', updated_at = NOW()
    WHERE group_id = NEW.id AND state ? 'cache_miss_recovery_count';
    RETURN NULL;
END;
$$;

CREATE TRIGGER trg_cache_miss_recovery AFTER UPDATE OF cache_miss_recovery_rate, cache_miss_recovery_requests, cache_miss_isolation_enabled ON groups
    FOR EACH ROW WHEN (NEW.sync_isolation_source_group_id = 0 AND (
        OLD.cache_miss_recovery_rate <> NEW.cache_miss_recovery_rate OR
        OLD.cache_miss_recovery_requests <> NEW.cache_miss_recovery_requests OR
        (OLD.cache_miss_isolation_enabled AND NOT NEW.cache_miss_isolation_enabled)))
    EXECUTE FUNCTION reset_cache_miss_recovery();
