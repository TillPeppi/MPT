-- Konten und Sitzungen: Kunden, Admins (getrennte Sitzungen, Token nur als SHA-256).
-- IDs: Text mit Präfix (z. B. m_3f9a…); Seed-IDs aus der Mock-API bleiben erhalten.

-- +goose Up

-- Neue ID: Präfix + "_" + 16 Hex-Zeichen (64 Bit Zufall).
-- +goose StatementBegin
CREATE FUNCTION new_id(prefix text) RETURNS text AS $$
  SELECT prefix || '_' || substr(replace(gen_random_uuid()::text, '-', ''), 1, 16);
$$ LANGUAGE sql VOLATILE;
-- +goose StatementEnd

CREATE TABLE members (
  id                   text PRIMARY KEY DEFAULT new_id('m'),
  email                citext NOT NULL UNIQUE,
  name                 text NOT NULL,
  phone                text NOT NULL DEFAULT '',
  birthday             date,
  goal                 text NOT NULL DEFAULT '',
  active               boolean NOT NULL DEFAULT true,
  -- B-7: Tarif und Gruppen für Buchungsbeschränkungen
  tariff               text NOT NULL DEFAULT '',
  groups               text[] NOT NULL DEFAULT '{}',
  trial_start          date,
  trial_end            date,
  next_measurement_due date,
  -- Interner Notizblock des Admins (Gesundheitsdaten möglich, nie an Kunden-Endpunkte)
  notes                text NOT NULL DEFAULT '',
  -- NULL = noch kein Passwort gesetzt (Einladung offen)
  password_hash        text,
  -- Einladung / Passwort-Reset: SHA-256 des Tokens (hex) + Ablauf
  invite_hash          text UNIQUE,
  invite_expires_at    timestamptz,
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now(),
  CHECK ((invite_hash IS NULL) = (invite_expires_at IS NULL)),
  CHECK (trial_end IS NULL OR trial_start IS NULL OR trial_end >= trial_start)
);
CREATE TRIGGER members_updated_at BEFORE UPDATE ON members FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE admins (
  id                   text PRIMARY KEY DEFAULT new_id('adm'),
  username             citext NOT NULL UNIQUE,
  name                 text NOT NULL,
  active               boolean NOT NULL DEFAULT true,
  password_hash        text,
  must_change_password boolean NOT NULL DEFAULT true,
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER admins_updated_at BEFORE UPDATE ON admins FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Kunden-Sitzungen (Cookie mpt_member). Der Klartext-Token existiert nur im Cookie.
CREATE TABLE member_sessions (
  token_hash text PRIMARY KEY,
  member_id  text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX member_sessions_member_idx ON member_sessions (member_id);
CREATE INDEX member_sessions_expires_idx ON member_sessions (expires_at);

-- Admin-Sitzungen (Cookie mpt_admin), getrennt von den Kunden-Sitzungen.
CREATE TABLE admin_sessions (
  token_hash text PRIMARY KEY,
  admin_id   text NOT NULL REFERENCES admins(id) ON DELETE CASCADE,
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX admin_sessions_admin_idx ON admin_sessions (admin_id);
CREATE INDEX admin_sessions_expires_idx ON admin_sessions (expires_at);

-- +goose Down
DROP TABLE admin_sessions;
DROP TABLE member_sessions;
DROP TABLE admins;
DROP TABLE members;
DROP FUNCTION new_id(text);
