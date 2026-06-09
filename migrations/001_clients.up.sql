CREATE TABLE clients (
    id                     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name                   VARCHAR(255) NOT NULL,
    api_key_hash           VARCHAR(64) NOT NULL UNIQUE,
    api_key_prefix         VARCHAR(8) NOT NULL,
    allowed_providers      TEXT[] NOT NULL DEFAULT '{}',
    preferred_provider     VARCHAR(50) DEFAULT 'auto',
    cost_limit_monthly_usd DECIMAL(10,2) DEFAULT 0,
    rate_limit_rpm         INTEGER DEFAULT 60,
    agency_profiles        TEXT[] DEFAULT '{}',
    is_active              BOOLEAN DEFAULT true,
    created_at             TIMESTAMPTZ DEFAULT now(),
    updated_at             TIMESTAMPTZ DEFAULT now()
);
