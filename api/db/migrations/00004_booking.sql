-- Buchung: Kleingruppen-Buchungen mit Warteliste, Platz-Überschreibungen, PT-/Check-up-Termine.

-- +goose Up

-- „Plätze freigeben“: Platzzahl für einen einzelnen Termin (fehlt = Kursstandard)
CREATE TABLE slot_overrides (
  course_id  text NOT NULL REFERENCES courses(id) ON DELETE CASCADE ON UPDATE CASCADE,
  date       date NOT NULL,
  spots      integer NOT NULL CHECK (spots >= 0),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (course_id, date)
);

-- Buchungen. Titel/Uhrzeit sind eine Kopie zum Buchungszeitpunkt, damit die Historie
-- auch nach Änderung oder Löschung eines Kurses lesbar bleibt (daher kein Fremdschlüssel auf courses).
CREATE TABLE bookings (
  id           text PRIMARY KEY DEFAULT new_id('bk'),
  course_id    text NOT NULL,
  date         date NOT NULL,
  start_time   time NOT NULL,
  title        text NOT NULL,
  -- NULL = vom Admin für eine Person ohne Konto angelegt
  member_id    text REFERENCES members(id) ON DELETE CASCADE,
  name         text NOT NULL,
  email        text NOT NULL DEFAULT '',
  status       text NOT NULL CHECK (status IN ('booked', 'waitlist', 'cancelled')),
  series_id    text,
  booked_by    text NOT NULL CHECK (booked_by IN ('member', 'admin')),
  -- Anwesenheit: NULL = nicht erfasst
  attended     boolean,
  -- B-4 (P2): weitere Personen [{name, memberId?}]
  participants jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(participants) = 'array'),
  created_at   timestamptz NOT NULL DEFAULT now(),
  cancelled_at timestamptz,
  CHECK ((status = 'cancelled') = (cancelled_at IS NOT NULL))
);
-- Belegung/Warteliste je Termin (Reihenfolge der Warteliste = created_at)
CREATE INDEX bookings_slot_idx ON bookings (course_id, date, status, created_at);
CREATE INDEX bookings_member_idx ON bookings (member_id, date);
CREATE INDEX bookings_series_idx ON bookings (series_id) WHERE series_id IS NOT NULL;
-- Ein Kunde hat pro Termin höchstens eine aktive Buchung (gebucht oder Warteliste)
CREATE UNIQUE INDEX bookings_one_active_per_member_idx
  ON bookings (course_id, date, member_id)
  WHERE status <> 'cancelled' AND member_id IS NOT NULL;

-- PT- und Check-up-Termine: Anfrage → bestätigt / abgelehnt / Gegenvorschlag
CREATE TABLE appointments (
  id                text PRIMARY KEY DEFAULT new_id('ap'),
  member_id         text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  name              text NOT NULL,
  email             text NOT NULL DEFAULT '',
  type              text NOT NULL CHECK (type IN ('pt', 'checkup')),
  status            text NOT NULL CHECK (status IN ('requested', 'confirmed', 'declined', 'counter')),
  preferred_date    date NOT NULL,
  preferred_start   time NOT NULL,
  alternative_date  date,
  alternative_start time,
  note              text NOT NULL DEFAULT '',
  -- Gegenvorschlag des Admins (Status counter)
  proposal_date     date,
  proposal_start    time,
  proposal_note     text NOT NULL DEFAULT '',
  -- Endgültiger Termin (Status confirmed)
  confirmed_date    date,
  confirmed_start   time,
  declined_by       text CHECK (declined_by IN ('admin', 'member')),
  admin_note        text NOT NULL DEFAULT '',
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  CHECK ((alternative_date IS NULL) = (alternative_start IS NULL)),
  CHECK ((proposal_date IS NULL) = (proposal_start IS NULL)),
  CHECK ((confirmed_date IS NULL) = (confirmed_start IS NULL)),
  CHECK (status <> 'counter' OR proposal_date IS NOT NULL),
  CHECK (status <> 'confirmed' OR confirmed_date IS NOT NULL),
  CHECK (status <> 'declined' OR declined_by IS NOT NULL)
);
CREATE TRIGGER appointments_updated_at BEFORE UPDATE ON appointments FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE INDEX appointments_member_idx ON appointments (member_id, created_at DESC);
CREATE INDEX appointments_open_idx ON appointments (status, created_at) WHERE status IN ('requested', 'counter');
CREATE INDEX appointments_confirmed_idx ON appointments (confirmed_date, confirmed_start) WHERE status = 'confirmed';

-- +goose Down
DROP TABLE appointments;
DROP TABLE bookings;
DROP TABLE slot_overrides;
