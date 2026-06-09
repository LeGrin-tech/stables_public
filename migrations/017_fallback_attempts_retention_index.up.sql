-- Index to speed up retention cleanup (DELETE WHERE created_at < cutoff)
CREATE INDEX IF NOT EXISTS idx_fallback_attempts_created_at ON fallback_attempts (created_at);
