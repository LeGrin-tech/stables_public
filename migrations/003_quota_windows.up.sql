CREATE TABLE quota_windows (
    id            SERIAL PRIMARY KEY,
    provider_id   VARCHAR(50) NOT NULL,
    window_start  TIMESTAMPTZ NOT NULL,
    window_end    TIMESTAMPTZ NOT NULL,
    request_count INTEGER DEFAULT 0,
    tokens_used   BIGINT DEFAULT 0,
    error_count   INTEGER DEFAULT 0,
    is_exhausted  BOOLEAN DEFAULT false,
    UNIQUE(provider_id, window_start)
);

CREATE INDEX idx_quota_provider_window ON quota_windows(provider_id, window_end DESC);
