ALTER TABLE usage_logs DROP COLUMN IF EXISTS cache_status;
ALTER TABLE usage_logs DROP COLUMN IF EXISTS cache_read_tokens;
ALTER TABLE usage_logs DROP COLUMN IF EXISTS cache_write_tokens;
