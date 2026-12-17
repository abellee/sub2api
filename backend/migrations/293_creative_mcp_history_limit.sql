-- Only the ten newest calls per user keep display data. Older operations
-- still need their idempotency claim and grant-scoped task/asset lookup.
CREATE TABLE IF NOT EXISTS creative_mcp_receipts (
    grant_id varchar(43) NOT NULL REFERENCES mcp_oauth_grants(id) ON DELETE CASCADE,
    operation_id varchar(96) NOT NULL,
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    fingerprint text NOT NULL,
    task_id text,
    status text NOT NULL,
    key_id bigint,
    group_id bigint,
    schema_id text,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (grant_id, operation_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS creative_mcp_receipt_task
    ON creative_mcp_receipts(grant_id,task_id) WHERE task_id IS NOT NULL;

CREATE OR REPLACE FUNCTION creative_mcp_claim_call() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    -- Concurrent inserts under different grants share the same ten slots.
    PERFORM pg_advisory_xact_lock(hashtextextended('creative-mcp-history:' || NEW.user_id, 0));
    IF EXISTS (SELECT 1 FROM creative_mcp_receipts WHERE grant_id=NEW.grant_id AND operation_id=NEW.operation_id) THEN
        RETURN NULL;
    END IF;
    RETURN NEW;
END;
$$;

CREATE OR REPLACE FUNCTION creative_mcp_trim_calls(owner_id bigint) RETURNS void LANGUAGE sql AS $$
    WITH removed AS (
        DELETE FROM creative_mcp_jobs
        WHERE (grant_id,operation_id) IN (
            SELECT grant_id,operation_id FROM creative_mcp_jobs WHERE user_id=owner_id
            ORDER BY created_at DESC,grant_id DESC,operation_id DESC OFFSET 10
        )
        RETURNING grant_id,operation_id,user_id,fingerprint,task_id,status,key_id,group_id,schema_id,created_at
    )
    INSERT INTO creative_mcp_receipts(grant_id,operation_id,user_id,fingerprint,task_id,status,key_id,group_id,schema_id,created_at)
    SELECT * FROM removed;
$$;

CREATE OR REPLACE FUNCTION creative_mcp_keep_recent() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM creative_mcp_trim_calls(NEW.user_id);
    RETURN NULL;
END;
$$;

DROP TRIGGER IF EXISTS creative_mcp_claim ON creative_mcp_jobs;
CREATE TRIGGER creative_mcp_claim BEFORE INSERT ON creative_mcp_jobs
    FOR EACH ROW EXECUTE FUNCTION creative_mcp_claim_call();
DROP TRIGGER IF EXISTS creative_mcp_trim ON creative_mcp_jobs;
CREATE TRIGGER creative_mcp_trim AFTER INSERT ON creative_mcp_jobs
    FOR EACH ROW EXECUTE FUNCTION creative_mcp_keep_recent();

SELECT creative_mcp_trim_calls(user_id)
FROM (SELECT user_id FROM creative_mcp_jobs GROUP BY user_id HAVING count(*) > 10) AS owners;

CREATE OR REPLACE VIEW creative_mcp_task_lookup AS
SELECT grant_id,user_id,operation_id,task_id,kind,model,spec,status,created_at,fingerprint,schema_id,key_id,group_id,group_alias
FROM creative_mcp_jobs
UNION ALL
SELECT grant_id,user_id,operation_id,task_id,''::text,''::text,''::text,status,created_at,fingerprint,schema_id,key_id,group_id,''::text
FROM creative_mcp_receipts;
