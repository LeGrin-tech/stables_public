ALTER TABLE clients
    DROP COLUMN IF EXISTS default_model,
    DROP COLUMN IF EXISTS fallback_chain,
    DROP COLUMN IF EXISTS strategies_enabled;
