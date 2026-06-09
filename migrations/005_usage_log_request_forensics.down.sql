DROP INDEX IF EXISTS idx_usage_operation_created;
DROP INDEX IF EXISTS idx_usage_chain_id;
DROP INDEX IF EXISTS idx_usage_request_id;

ALTER TABLE usage_logs
    DROP COLUMN IF EXISTS integration_path,
    DROP COLUMN IF EXISTS modality,
    DROP COLUMN IF EXISTS operation,
    DROP COLUMN IF EXISTS routed_provider,
    DROP COLUMN IF EXISTS requested_provider,
    DROP COLUMN IF EXISTS chain_id,
    DROP COLUMN IF EXISTS root_request_id,
    DROP COLUMN IF EXISTS request_id;
