-- Retain the generation type when a call leaves the ten-entry history.
ALTER TABLE creative_mcp_receipts ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT '';

CREATE OR REPLACE FUNCTION creative_mcp_trim_calls(owner_id bigint) RETURNS void LANGUAGE sql AS $$
    WITH removed AS (
        DELETE FROM creative_mcp_jobs
        WHERE (grant_id,operation_id) IN (
            SELECT grant_id,operation_id FROM creative_mcp_jobs WHERE user_id=owner_id
            ORDER BY created_at DESC,grant_id DESC,operation_id DESC OFFSET 10
        )
        RETURNING grant_id,operation_id,user_id,fingerprint,task_id,status,key_id,group_id,schema_id,created_at,kind
    )
    INSERT INTO creative_mcp_receipts(grant_id,operation_id,user_id,fingerprint,task_id,status,key_id,group_id,schema_id,created_at,kind)
    SELECT * FROM removed;
$$;
