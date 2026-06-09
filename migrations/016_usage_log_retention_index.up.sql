-- Index to speed up retention cleanup (DELETE WHERE created_at < cutoff)
CREATE INDEX IF NOT EXISTS idx_usage_logs_created_at ON usage_logs (created_at);
