ALTER TABLE groups
    ADD COLUMN cache_miss_isolation_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN cache_miss_isolation_input_tokens BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN cache_miss_isolation_requests BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN cache_miss_isolation_child BOOLEAN NOT NULL DEFAULT FALSE;

DROP INDEX idx_groups_sync_isolation_source;
CREATE UNIQUE INDEX idx_groups_sync_isolation_source ON groups (sync_isolation_source_group_id, cache_miss_isolation_child)
    WHERE sync_isolation_source_group_id > 0 AND deleted_at IS NULL;

-- Isolation children keep their own rate links instead of inheriting self-links.
CREATE OR REPLACE FUNCTION propagate_sync_isolation_group() RETURNS TRIGGER LANGUAGE plpgsql AS $$
DECLARE assignments TEXT; child_id BIGINT;
BEGIN
    IF NEW.sync_isolation_source_group_id>0 THEN RETURN NULL; END IF;
    SELECT string_agg(format('%I=s.%I',attname,attname), ',' ORDER BY attnum) INTO assignments
    FROM pg_attribute WHERE attrelid='groups'::regclass AND attnum>0 AND NOT attisdropped
        AND attname NOT IN ('id','name','i18n','created_at','updated_at','is_exclusive',
            'duplicate_operation_id','rate_sync_group_ids','cache_miss_isolation_child',
            'cache_miss_isolation_enabled','sync_isolation_enabled','sync_isolation_source_group_id');
    FOR child_id IN SELECT id FROM groups WHERE sync_isolation_source_group_id=NEW.id AND deleted_at IS NULL LOOP
        EXECUTE format('UPDATE groups c SET %s, sync_isolation_enabled=FALSE, cache_miss_isolation_enabled=FALSE, updated_at=NOW()
            FROM groups s WHERE s.id=$1 AND c.id=$2',assignments) USING NEW.id,child_id;
        INSERT INTO auth_cache_invalidation_outbox (cache_key)
            SELECT encode(sha256(convert_to(key,'UTF8')),'hex') FROM api_keys
            WHERE group_id=child_id AND deleted_at IS NULL;
        INSERT INTO scheduler_outbox (event_type,group_id) VALUES ('group_changed',child_id);
    END LOOP;
    IF OLD.sync_isolation_enabled IS DISTINCT FROM NEW.sync_isolation_enabled
       OR OLD.cache_miss_isolation_enabled IS DISTINCT FROM NEW.cache_miss_isolation_enabled THEN
        INSERT INTO auth_cache_invalidation_outbox (cache_key)
            SELECT encode(sha256(convert_to(key,'UTF8')),'hex') FROM api_keys
            WHERE group_id=NEW.id AND deleted_at IS NULL;
    END IF;
    -- Changing a threshold restarts a pending streak. A user already isolated waits for a hit.
    IF OLD.cache_miss_isolation_input_tokens <> NEW.cache_miss_isolation_input_tokens
        OR OLD.cache_miss_isolation_requests <> NEW.cache_miss_isolation_requests THEN
        UPDATE sync_isolation_windows SET state=state-'cache_miss_count',updated_at=NOW()
            WHERE group_id=NEW.id AND state ? 'cache_miss_count';
    END IF;
    IF OLD.sync_isolation_enabled AND NOT NEW.sync_isolation_enabled THEN
        UPDATE sync_isolation_windows SET state=state-'isolated'-'events',updated_at=NOW() WHERE group_id=NEW.id;
        UPDATE api_keys SET group_id=NEW.id,updated_at=NOW()
            WHERE group_id IN (SELECT id FROM groups WHERE sync_isolation_source_group_id=NEW.id AND NOT cache_miss_isolation_child)
            AND deleted_at IS NULL;
    END IF;
    IF OLD.cache_miss_isolation_enabled AND NOT NEW.cache_miss_isolation_enabled THEN
        UPDATE sync_isolation_windows SET state=state-'cache_miss_count'-'cache_miss_isolated',updated_at=NOW() WHERE group_id=NEW.id;
        -- When both rules apply the cache-miss group takes precedence over the sync group.
        UPDATE api_keys k SET group_id=COALESCE((
            SELECT c.id FROM groups c JOIN sync_isolation_windows w ON w.group_id=c.sync_isolation_source_group_id
            JOIN user_allowed_groups a ON a.group_id=c.id AND a.user_id=w.user_id
            WHERE w.group_id=NEW.id AND w.user_id=k.user_id AND w.state @> '{"isolated":true}'
                AND NOT c.cache_miss_isolation_child AND c.deleted_at IS NULL
        ),NEW.id),updated_at=NOW()
        WHERE k.group_id IN (SELECT id FROM groups WHERE sync_isolation_source_group_id=NEW.id AND cache_miss_isolation_child)
            AND k.deleted_at IS NULL;
    END IF;
    IF NOT NEW.sync_isolation_enabled AND NOT NEW.cache_miss_isolation_enabled
        AND (OLD.sync_isolation_enabled OR OLD.cache_miss_isolation_enabled) THEN
        DELETE FROM sync_isolation_windows WHERE group_id=NEW.id;
    END IF;
    RETURN NULL;
END;
$$;

-- Serialize automatic names across sources whose long names share a prefix.
CREATE FUNCTION isolation_group_name(source_name TEXT, cache_miss BOOLEAN) RETURNS TEXT LANGUAGE plpgsql AS $$
DECLARE candidate TEXT; suffix TEXT; attempt INTEGER := 1; label TEXT := CASE WHEN cache_miss THEN '无缓' ELSE '同步' END;
BEGIN
    PERFORM pg_advisory_xact_lock(hashtextextended('sync_isolation_group_names',0));
    LOOP
        suffix := ' ['||label||CASE WHEN attempt=1 THEN '' ELSE ' '||attempt END||']';
        candidate := left(source_name,100-char_length(suffix))||suffix;
        IF NOT EXISTS (SELECT 1 FROM groups WHERE name=candidate AND deleted_at IS NULL) THEN
            RETURN candidate;
        END IF;
        attempt := attempt+1;
    END LOOP;
END;
$$;
