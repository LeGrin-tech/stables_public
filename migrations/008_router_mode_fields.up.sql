ALTER TABLE usage_logs
    ADD COLUMN router_mode VARCHAR(16) NOT NULL DEFAULT 'direct',
    ADD COLUMN smart_strategy VARCHAR(32) NOT NULL DEFAULT '';
