ALTER TABLE usage_logs
    ADD COLUMN request_id VARCHAR(64),
    ADD COLUMN root_request_id VARCHAR(64),
    ADD COLUMN chain_id VARCHAR(64),
    ADD COLUMN requested_provider VARCHAR(50),
    ADD COLUMN routed_provider VARCHAR(50),
    ADD COLUMN operation VARCHAR(50),
    ADD COLUMN modality VARCHAR(32),
    ADD COLUMN integration_path VARCHAR(64);

UPDATE usage_logs
SET request_id = COALESCE(request_id, CONCAT('legacy-', id::text)),
    root_request_id = COALESCE(root_request_id, CONCAT('legacy-', id::text)),
    chain_id = COALESCE(chain_id, CONCAT('legacy-', id::text)),
    operation = COALESCE(operation, 'chat.completions'),
    modality = COALESCE(modality, 'text'),
    routed_provider = COALESCE(routed_provider, provider_used),
    integration_path = COALESCE(integration_path, 'legacy_unknown');

ALTER TABLE usage_logs
    ALTER COLUMN request_id SET NOT NULL,
    ALTER COLUMN root_request_id SET NOT NULL,
    ALTER COLUMN chain_id SET NOT NULL;

CREATE INDEX idx_usage_request_id ON usage_logs(request_id);
CREATE INDEX idx_usage_chain_id ON usage_logs(chain_id);
CREATE INDEX idx_usage_operation_created ON usage_logs(operation, created_at DESC);
