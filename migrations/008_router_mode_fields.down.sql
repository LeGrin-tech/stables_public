ALTER TABLE usage_logs
    DROP COLUMN IF EXISTS smart_strategy,
    DROP COLUMN IF EXISTS router_mode;
