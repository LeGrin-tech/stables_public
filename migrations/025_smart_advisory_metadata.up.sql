ALTER TABLE usage_logs
  ADD COLUMN IF NOT EXISTS advisory_complexity varchar(16) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS advisory_score double precision NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS advisory_recommended_provider varchar(50) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS advisory_recommended_model text NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS advisory_incompatible_skipped_count integer NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_usage_smart_advisory_recent
  ON usage_logs (created_at DESC)
  WHERE router_mode = 'smart' AND smart_strategy = 'advisory';
