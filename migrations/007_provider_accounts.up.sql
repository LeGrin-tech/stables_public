CREATE TABLE provider_accounts (
    id              SERIAL PRIMARY KEY,
    provider        VARCHAR(50) NOT NULL,
    label           VARCHAR(100) NOT NULL,
    credential_owner VARCHAR(16) NOT NULL DEFAULT 'house',
    env_var_name    VARCHAR(100),
    is_active       BOOLEAN NOT NULL DEFAULT true,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE client_provider_bindings (
    id                  SERIAL PRIMARY KEY,
    client_id           UUID NOT NULL REFERENCES clients(id),
    provider            VARCHAR(50) NOT NULL,
    provider_account_id INTEGER NOT NULL REFERENCES provider_accounts(id),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(client_id, provider)
);

CREATE INDEX idx_provider_accounts_provider ON provider_accounts(provider);
CREATE INDEX idx_client_provider_bindings_client ON client_provider_bindings(client_id);
