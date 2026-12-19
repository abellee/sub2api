CREATE INDEX CONCURRENTLY IF NOT EXISTS creative_mcp_jobs_created_idx ON creative_mcp_jobs (created_at);
CREATE INDEX CONCURRENTLY IF NOT EXISTS creative_mcp_receipts_created_idx ON creative_mcp_receipts (created_at);
