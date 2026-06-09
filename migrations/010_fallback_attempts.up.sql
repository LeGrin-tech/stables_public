CREATE TABLE fallback_attempts (
    id BIGSERIAL PRIMARY KEY,
    root_request_id VARCHAR(64) NOT NULL,
    request_id VARCHAR(64) NOT NULL,
    hop_seq INTEGER NOT NULL DEFAULT 0,
    source_provider VARCHAR(50),
    source_model VARCHAR(100),
    target_provider VARCHAR(50) NOT NULL,
    target_model VARCHAR(100) NOT NULL,
    decision_reason VARCHAR(50) NOT NULL DEFAULT '',
    trigger_error_type VARCHAR(50) NOT NULL DEFAULT '',
    trigger_status INTEGER NOT NULL DEFAULT 0,
    latency_ms INTEGER NOT NULL DEFAULT 0,
    succeeded BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_fallback_attempts_root ON fallback_attempts(root_request_id);
