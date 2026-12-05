CREATE INDEX IF NOT EXISTS idx_affiliate_relationship_logs_action_created
ON user_affiliate_relationship_logs(action, created_at DESC, id DESC);
