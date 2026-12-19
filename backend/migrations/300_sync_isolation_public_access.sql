-- 关闭公开分组限制会清掉原组的显式授权，用户仍可访问原组时保留隔离组。
CREATE OR REPLACE FUNCTION revoke_sync_isolation_access() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM user_allowed_groups a
    USING groups child, groups source, users u
    WHERE a.user_id = OLD.user_id AND a.group_id = child.id
      AND child.sync_isolation_source_group_id = OLD.group_id
      AND source.id = OLD.group_id AND u.id = OLD.user_id
      AND (source.is_exclusive OR source.subscription_type = 'subscription' OR u.restrict_public_groups);
    RETURN NULL;
END;
$$;
