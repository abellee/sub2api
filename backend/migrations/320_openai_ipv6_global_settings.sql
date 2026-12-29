-- Carry forward a single unambiguous network and shared rotation interval.
-- Conflicting legacy settings stay in place until the administrator chooses a network.
WITH legacy AS (
    SELECT extra->'openai_ipv6_pool' AS pool
    FROM accounts
    WHERE deleted_at IS NULL AND platform = 'openai' AND type = 'oauth'
      AND extra->'openai_ipv6_pool'->>'cidr' <> ''
), defaults AS (
    SELECT min(pool->>'cidr') AS cidr, min(coalesce(pool->>'interface', '')) AS device,
           min(coalesce(pool->>'interval_minutes', '60')) FILTER (WHERE pool->>'strategy' = 'shared') AS minutes,
           count(DISTINCT (pool->>'cidr', coalesce(pool->>'interface', ''))) > 1 OR
           count(DISTINCT coalesce(pool->>'interval_minutes', '60')) FILTER (WHERE pool->>'strategy' = 'shared') > 1 AS multiple
    FROM legacy
)
INSERT INTO settings (key, value)
SELECT 'openai_oauth_ipv6_pool',
       CASE WHEN multiple THEN '{"legacy_multiple":true}'
            ELSE jsonb_build_object('cidr', cidr, 'interface', device, 'interval_minutes', coalesce(minutes, '60')::int)::text
       END
FROM defaults WHERE cidr IS NOT NULL
ON CONFLICT (key) DO UPDATE
SET value = (settings.value::jsonb || excluded.value::jsonb)::text, updated_at = now()
WHERE coalesce(settings.value::jsonb->>'cidr','') = '';

UPDATE accounts
SET extra = jsonb_set(extra, '{openai_ipv6_pool}', jsonb_build_object('strategy', extra->'openai_ipv6_pool'->>'strategy')),
    updated_at = now()
WHERE deleted_at IS NULL AND platform = 'openai' AND type = 'oauth'
  AND extra->'openai_ipv6_pool'->>'cidr' <> ''
  AND EXISTS (SELECT 1 FROM settings WHERE key = 'openai_oauth_ipv6_pool' AND value::jsonb->>'cidr' <> '');
