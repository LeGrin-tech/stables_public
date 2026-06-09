ALTER TABLE usage_logs
    DROP COLUMN IF EXISTS tool_call_count,
    DROP COLUMN IF EXISTS has_tool_use;
