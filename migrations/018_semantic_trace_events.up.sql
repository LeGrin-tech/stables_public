-- Semantic trace event log for request-level observability (v1 parity: semantic-trace.js)
CREATE TABLE IF NOT EXISTS semantic_trace_events (
    id SERIAL PRIMARY KEY,
    trace_id VARCHAR(64) NOT NULL,
    run_id VARCHAR(64),
    request_id VARCHAR(64),
    session_id VARCHAR(64),
    turn_id VARCHAR(64),
    event_seq INTEGER NOT NULL DEFAULT 0,
    event_type VARCHAR(32) NOT NULL,
    arm VARCHAR(32) DEFAULT 'default',
    client_id VARCHAR(64),
    agent_name VARCHAR(64),
    agent_role VARCHAR(64),
    payload_json TEXT,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_semantic_trace_trace_id ON semantic_trace_events (trace_id);
CREATE INDEX IF NOT EXISTS idx_semantic_trace_created_at ON semantic_trace_events (created_at);
