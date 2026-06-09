CREATE UNIQUE INDEX IF NOT EXISTS idx_clients_name_unique ON clients (name) WHERE is_active = true;
