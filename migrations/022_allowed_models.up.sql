ALTER TABLE clients ADD COLUMN allowed_models TEXT[] NOT NULL DEFAULT '{}';
