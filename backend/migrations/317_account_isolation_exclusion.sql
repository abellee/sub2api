CREATE OR REPLACE FUNCTION sync_isolation_bindings(source_id BIGINT, child_id BIGINT, only_table TEXT DEFAULT NULL) RETURNS VOID
LANGUAGE plpgsql AS $$
DECLARE relation_name TEXT; columns TEXT;
BEGIN
    -- 新建和后续同步共用此处。只过滤账号，渠道、路由和用户倍率仍完整复制。
    IF only_table IS NULL OR only_table = 'account_groups' THEN
        DELETE FROM account_groups WHERE group_id = child_id;
        INSERT INTO account_groups (account_id, group_id, priority, created_at)
        SELECT ag.account_id, child_id, ag.priority, ag.created_at
        FROM account_groups ag
        JOIN accounts a ON a.id = ag.account_id
        WHERE ag.group_id = source_id
          AND (a.extra -> 'exclude_from_isolation_groups') IS DISTINCT FROM 'true'::jsonb;
    END IF;

    FOREACH relation_name IN ARRAY ARRAY['channel_groups','composite_model_routes','user_group_rate_multipliers'] LOOP
        IF only_table IS NOT NULL AND relation_name<>only_table THEN CONTINUE; END IF;
        SELECT string_agg(quote_ident(attname), ',' ORDER BY attnum) INTO columns
        FROM pg_attribute WHERE attrelid=relation_name::regclass AND attnum>0 AND NOT attisdropped
            AND attname<>'id';
        EXECUTE format('DELETE FROM %I WHERE group_id=$1',relation_name) USING child_id;
        EXECUTE format('INSERT INTO %I (%s) SELECT %s FROM %I r
            CROSS JOIN LATERAL jsonb_populate_record(NULL::%I, to_jsonb(r) || jsonb_build_object(''group_id'',$2)) c
            WHERE r.group_id=$1',relation_name,columns,
            (SELECT string_agg('c.'||quote_ident(attname), ',' ORDER BY attnum)
                FROM pg_attribute WHERE attrelid=relation_name::regclass AND attnum>0 AND NOT attisdropped AND attname<>'id'),
            relation_name,relation_name) USING source_id,child_id;
    END LOOP;
END;
$$;
