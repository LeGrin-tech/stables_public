ALTER TABLE clients
    ADD COLUMN default_model VARCHAR(255) DEFAULT '' NOT NULL,
    ADD COLUMN fallback_chain JSONB DEFAULT '[]'::jsonb NOT NULL,
    ADD COLUMN strategies_enabled TEXT[] DEFAULT '{}' NOT NULL;
