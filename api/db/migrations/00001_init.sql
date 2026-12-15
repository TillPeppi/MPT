-- Grundlage: Erweiterungen und gemeinsame Hilfsfunktion. Fachtabellen folgen in Schritt 3.

-- +goose Up
CREATE EXTENSION IF NOT EXISTS citext;

-- Setzt updated_at bei jedem UPDATE (wird von den Fachtabellen per Trigger genutzt).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION set_updated_at() RETURNS trigger AS $$
BEGIN
  NEW.updated_at = now();
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION IF EXISTS set_updated_at();
DROP EXTENSION IF EXISTS citext;
