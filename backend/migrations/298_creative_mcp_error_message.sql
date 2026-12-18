-- Only the ten recent jobs keep display data. Receipts remain minimal.
ALTER TABLE creative_mcp_jobs ADD COLUMN IF NOT EXISTS error_message text NOT NULL DEFAULT '';

CREATE OR REPLACE VIEW creative_mcp_task_lookup AS
SELECT grant_id,user_id,operation_id,task_id,kind,model,spec,status,created_at,fingerprint,schema_id,key_id,group_id,group_alias,error_message
FROM creative_mcp_jobs
UNION ALL
SELECT grant_id,user_id,operation_id,task_id,''::text,''::text,''::text,status,created_at,fingerprint,schema_id,key_id,group_id,''::text,''::text
FROM creative_mcp_receipts;
