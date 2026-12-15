-- Check-in/Auschecken im Studio (Phase 1: NFC-Tag bzw. QR-Code an der Station) und Selbst-Eintragen.
-- Regel (Konzept 05.12.2026): Kunden tragen ihr Training erst nach dem Auschecken ein; der Server prüft das.
-- Trainer tragen über den Admin jederzeit ein (z. B. Personal Training auf dem iPad).

-- +goose Up

-- Station = ein NFC-Tag/QR-Code im Studio. Gespeichert wird nur der SHA-256-Hash des Tokens.
CREATE TABLE checkin_stations (
  id           text PRIMARY KEY DEFAULT new_id('st'),
  name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
  token_hash   text NOT NULL UNIQUE,
  active       boolean NOT NULL DEFAULT true,
  created_at   timestamptz NOT NULL DEFAULT now(),
  last_used_at timestamptz
);

CREATE TABLE checkins (
  id             text PRIMARY KEY DEFAULT new_id('ci'),
  member_id      text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  station_id     text REFERENCES checkin_stations(id) ON DELETE SET NULL,
  source         text NOT NULL CHECK (source IN ('station', 'staff')),
  checked_in_at  timestamptz NOT NULL DEFAULT now(),
  checked_out_at timestamptz,
  out_source     text CHECK (out_source IN ('member', 'staff', 'auto')),
  CHECK ((checked_out_at IS NULL) = (out_source IS NULL)),
  CHECK (checked_out_at IS NULL OR checked_out_at >= checked_in_at)
);
-- Höchstens ein offener Check-in je Kunde.
CREATE UNIQUE INDEX checkins_open_idx ON checkins (member_id) WHERE checked_out_at IS NULL;
CREATE INDEX checkins_time_idx ON checkins (checked_in_at);

-- Wer hat den Trainingseintrag angelegt? Kunden dürfen nur eigene Einträge ändern/löschen.
ALTER TABLE training_logs
  ADD COLUMN entered_by text NOT NULL DEFAULT 'admin' CHECK (entered_by IN ('admin', 'member'));

-- +goose Down
ALTER TABLE training_logs DROP COLUMN entered_by;
DROP TABLE checkins;
DROP TABLE checkin_stations;
