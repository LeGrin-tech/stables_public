DROP INDEX IF EXISTS idx_usage_billing_mode;

ALTER TABLE usage_logs
    DROP COLUMN IF EXISTS provider_observability_json,
    DROP COLUMN IF EXISTS strategy_confidence,
    DROP COLUMN IF EXISTS projected_savings_usd,
    DROP COLUMN IF EXISTS observability_confidence,
    DROP COLUMN IF EXISTS cost_truth_source,
    DROP COLUMN IF EXISTS billing_mode;
