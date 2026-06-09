ALTER TABLE usage_logs
    ADD COLUMN has_tool_use BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN tool_call_count INTEGER NOT NULL DEFAULT 0;
