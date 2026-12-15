-- Kundendaten: Messungen, Check-ups, Wochenrecaps, Shop-Anfragen.
-- Messungen, Check-ups, Recaps und interne Notizen sind Gesundheitsdaten (Art. 9 DSGVO):
-- Zugriff nur über die API (Admin oder betroffener Kunde), beim Löschen des Kunden kaskadierend entfernt.

-- +goose Up

CREATE TABLE measurements (
  id         text PRIMARY KEY DEFAULT new_id('ms'),
  member_id  text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  date       date NOT NULL,
  weight     numeric(6,2),                  -- kg
  lean_mass  numeric(6,2),                  -- Magermasse kg
  bodyfat    numeric(5,2) CHECK (bodyfat IS NULL OR bodyfat BETWEEN 0 AND 100),  -- %
  skinfolds  jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(skinfolds) = 'object'),  -- Messpunkt → mm
  girths     jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(girths) = 'object'),     -- Messpunkt → cm
  note       text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER measurements_updated_at BEFORE UPDATE ON measurements FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE INDEX measurements_member_idx ON measurements (member_id, date DESC);

-- Check-up (nur Admin sichtbar): Screen Überkopfkniebeuge + Notiz, verknüpft mit Messung und Plan
CREATE TABLE checkups (
  id             text PRIMARY KEY DEFAULT new_id('cu'),
  member_id      text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  date           date NOT NULL,
  measurement_id text REFERENCES measurements(id) ON DELETE SET NULL,
  plan_id        text REFERENCES plans(id) ON DELETE SET NULL,
  -- Punkt-ID → {flag, note}
  screen         jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(screen) = 'object'),
  note           text NOT NULL DEFAULT '',
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER checkups_updated_at BEFORE UPDATE ON checkups FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE INDEX checkups_member_idx ON checkups (member_id, date DESC);

-- Wochenrecap: einmal je Kunde und ISO-Woche; Score berechnet der Server beim Absenden
CREATE TABLE recaps (
  id         text PRIMARY KEY DEFAULT new_id('rc'),
  member_id  text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  week       text NOT NULL CHECK (week ~ '^\d{4}-W\d{2}$'),
  week_start date NOT NULL CHECK (extract(isodow FROM week_start) = 1),
  -- Frage-ID → Antwort (Zahl, Ja/Nein, Text)
  answers    jsonb NOT NULL CHECK (jsonb_typeof(answers) = 'object'),
  sessions   integer NOT NULL CHECK (sessions >= 0),
  -- {training, schlaf, ernaehrung, energie} → 0–100
  components jsonb NOT NULL CHECK (jsonb_typeof(components) = 'object'),
  score      numeric(5,2) NOT NULL CHECK (score BETWEEN 0 AND 100),
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (member_id, week)
);
CREATE INDEX recaps_week_idx ON recaps (week_start);

-- Shop-Anfragen (keine Zahlung). Beim Löschen eines Kunden bleiben sie anonymisiert erhalten.
CREATE SEQUENCE order_no_seq START 1001;
CREATE TABLE orders (
  id             text PRIMARY KEY DEFAULT new_id('o'),
  no             text NOT NULL UNIQUE DEFAULT 'MPT-' || nextval('order_no_seq'),
  member_id      text REFERENCES members(id) ON DELETE SET NULL,
  status         text NOT NULL DEFAULT 'neu' CHECK (status IN ('neu', 'bestaetigt', 'bereit', 'abgeholt', 'abgelehnt')),
  customer_name  text NOT NULL,
  customer_email text NOT NULL DEFAULT '',
  customer_phone text NOT NULL DEFAULT '',
  customer_note  text NOT NULL DEFAULT '',
  total          numeric(10,2) NOT NULL CHECK (total >= 0),
  internal_note  text NOT NULL DEFAULT '',  -- nur Admin
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER orders_updated_at BEFORE UPDATE ON orders FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE INDEX orders_member_idx ON orders (member_id, created_at DESC);
CREATE INDEX orders_open_idx ON orders (status, created_at) WHERE status IN ('neu', 'bestaetigt', 'bereit');

-- Positionen: Name und Preis sind eine Kopie zum Anfragezeitpunkt (kein Fremdschlüssel auf products)
CREATE TABLE order_items (
  order_id   text NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
  pos        smallint NOT NULL CHECK (pos >= 1),
  product_id text NOT NULL,
  name       text NOT NULL,
  variant    text NOT NULL DEFAULT '',
  qty        integer NOT NULL CHECK (qty >= 1),
  price      numeric(10,2) NOT NULL CHECK (price >= 0),
  sum        numeric(10,2) NOT NULL CHECK (sum >= 0),
  PRIMARY KEY (order_id, pos)
);

-- DSGVO: Kunde gelöscht → personenbezogene Daten in seinen Anfragen entfernen (Buchhaltung bleibt)
-- +goose StatementBegin
CREATE FUNCTION anonymize_member_orders() RETURNS trigger AS $$
BEGIN
  UPDATE orders
     SET customer_name = 'Gelöschter Kunde', customer_email = '', customer_phone = '', customer_note = ''
   WHERE member_id = OLD.id;
  RETURN OLD;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd
CREATE TRIGGER members_anonymize_orders BEFORE DELETE ON members FOR EACH ROW EXECUTE FUNCTION anonymize_member_orders();

-- +goose Down
DROP TRIGGER members_anonymize_orders ON members;
DROP FUNCTION anonymize_member_orders();
DROP TABLE order_items;
DROP TABLE orders;
DROP SEQUENCE order_no_seq;
DROP TABLE recaps;
DROP TABLE checkups;
DROP TABLE measurements;
