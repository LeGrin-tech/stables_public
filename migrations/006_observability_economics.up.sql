ALTER TABLE usage_logs
    ADD COLUMN billing_mode VARCHAR(32) NOT NULL DEFAULT 'unknown',
    ADD COLUMN cost_truth_source VARCHAR(32) NOT NULL DEFAULT 'none',
    ADD COLUMN observability_confidence VARCHAR(16) NOT NULL DEFAULT 'unknown',
    ADD COLUMN projected_savings_usd DOUBLE PRECISION NOT NULL DEFAULT 0,
    ADD COLUMN strategy_confidence VARCHAR(16) NOT NULL DEFAULT '',
    ADD COLUMN provider_observability_json TEXT NOT NULL DEFAULT '{}';

CREATE INDEX idx_usage_billing_mode ON usage_logs(billing_mode);
