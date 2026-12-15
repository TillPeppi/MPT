-- Kontaktanfragen von der Website (POST /api/contact). Versand per Mail folgt in Schritt 12:
-- Einträge mit sent_at IS NULL sind noch nicht verschickt.

-- +goose Up

CREATE TABLE contact_messages (
  id         text PRIMARY KEY DEFAULT new_id('ct'),
  form_id    text NOT NULL,
  -- Felder des Formulars (deutsche Bezeichnung → Wert), nur bekannte Felder mit Längenlimit
  fields     jsonb NOT NULL CHECK (jsonb_typeof(fields) = 'object'),
  ip         text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  sent_at    timestamptz
);
CREATE INDEX contact_messages_unsent_idx ON contact_messages (created_at) WHERE sent_at IS NULL;

-- +goose Down
DROP TABLE contact_messages;
