DROP INDEX IF EXISTS idx_usage_smart_advisory_recent;

ALTER TABLE usage_logs
  DROP COLUMN IF EXISTS advisory_incompatible_skipped_count,
  DROP COLUMN IF EXISTS advisory_recommended_model,
  DROP COLUMN IF EXISTS advisory_recommended_provider,
  DROP COLUMN IF EXISTS advisory_score,
  DROP COLUMN IF EXISTS advisory_complexity;
