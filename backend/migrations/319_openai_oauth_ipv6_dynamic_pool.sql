-- Preserve the subnet and per-session affinity of the former batch policy.
UPDATE accounts
SET extra = jsonb_set(extra, '{openai_ipv6_pool}',
    ((extra->'openai_ipv6_pool') - 'batch_size' - 'interval_minutes') || '{"strategy":"session"}'::jsonb),
    updated_at = NOW()
WHERE platform = 'openai' AND type = 'oauth' AND deleted_at IS NULL
  AND extra #>> '{openai_ipv6_pool,strategy}' = 'rotation';
