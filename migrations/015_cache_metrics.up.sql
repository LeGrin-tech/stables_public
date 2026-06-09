ALTER TABLE usage_logs ADD COLUMN cache_status VARCHAR(10);
ALTER TABLE usage_logs ADD COLUMN cache_read_tokens INTEGER DEFAULT 0;
ALTER TABLE usage_logs ADD COLUMN cache_write_tokens INTEGER DEFAULT 0;

COMMENT ON COLUMN usage_logs.cache_status IS 'HIT, MISS, BYPASS, or NULL (not applicable)';
COMMENT ON COLUMN usage_logs.cache_read_tokens IS 'Provider-reported cached input tokens (Anthropic cache_read_input_tokens, OpenAI cached_tokens)';
COMMENT ON COLUMN usage_logs.cache_write_tokens IS 'Provider-reported cache creation tokens (Anthropic cache_creation_input_tokens)';
