-- Older clients could stop polling before the signed failure callback arrived.
-- Only reconcile confirmed failures, never the initial acceptance_unknown report.
WITH failures AS (
    SELECT j.grant_id, j.operation_id
    FROM creative_mcp_task_lookup j
    WHERE j.status IN ('submitting','processing','settling','acceptance_unknown')
      AND j.task_id IS NOT NULL
      AND EXISTS (
          SELECT 1 FROM ops_error_logs e
          WHERE e.request_id = j.task_id AND e.user_id = j.user_id AND e.api_key_id = j.key_id
            AND e.error_source = 'mcp' AND e.error_body ~ '"code"[[:space:]]*:[[:space:]]*"media_failed"'
      )
      AND NOT EXISTS (
          SELECT 1 FROM media_generation_files f
          WHERE f.task_id = j.task_id AND f.user_id = j.user_id AND f.api_key_id = j.key_id AND f.ready
      )
), updated_jobs AS (
    UPDATE creative_mcp_jobs j SET status = 'failed', error_message = ''
    FROM failures f WHERE j.grant_id = f.grant_id AND j.operation_id = f.operation_id
      AND j.status IN ('submitting','processing','settling','acceptance_unknown')
)
UPDATE creative_mcp_receipts r SET status = 'failed'
FROM failures f WHERE r.grant_id = f.grant_id AND r.operation_id = f.operation_id
  AND r.status IN ('submitting','processing','settling','acceptance_unknown');
