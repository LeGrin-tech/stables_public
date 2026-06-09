CREATE TABLE agency_sessions (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id      UUID REFERENCES clients(id),
    profile        VARCHAR(100) NOT NULL,
    task           TEXT NOT NULL,
    status         VARCHAR(20) DEFAULT 'running',
    steps_executed INTEGER DEFAULT 0,
    conversation   JSONB,
    tool_calls     JSONB,
    result         TEXT,
    started_at     TIMESTAMPTZ DEFAULT now(),
    completed_at   TIMESTAMPTZ
);
