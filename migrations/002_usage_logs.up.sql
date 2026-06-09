CREATE TABLE usage_logs (
    id              BIGSERIAL PRIMARY KEY,
    client_id       UUID REFERENCES clients(id),
    provider_used   VARCHAR(50) NOT NULL,
    model_requested VARCHAR(100),
    model_actual    VARCHAR(100),
    is_paid         BOOLEAN NOT NULL,
    tokens_input    INTEGER DEFAULT 0,
    tokens_output   INTEGER DEFAULT 0,
    cost_usd        DECIMAL(10,6) DEFAULT 0,
    latency_ms      INTEGER,
    status_code     INTEGER,
    error_message   TEXT,
    had_thinking    BOOLEAN DEFAULT false,
    fallback_chain  TEXT[],
    created_at      TIMESTAMPTZ DEFAULT now()
);

CREATE INDEX idx_usage_client_created ON usage_logs(client_id, created_at DESC);
CREATE INDEX idx_usage_provider_created ON usage_logs(provider_used, created_at DESC);
CREATE INDEX idx_usage_is_paid ON usage_logs(is_paid, created_at DESC);
