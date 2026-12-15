-- Datenschutz (DSGVO): Protokoll darf beim Löschen eines Kunden pseudonymisiert werden,
-- Shop-Anfragen verlieren auch die interne Notiz, Index für Datumsabfragen auf bookings.

-- +goose Up

-- audit_log bleibt nur anfügbar: DELETE ist verboten; UPDATE nur, um actor_name und/oder ip auf '' zu setzen
-- (alle anderen Spalten müssen unverändert bleiben). Alles andere → Exception.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_log_append_only() RETURNS trigger AS $$
BEGIN
  IF TG_OP = 'UPDATE'
     AND (NEW.actor_name = OLD.actor_name OR NEW.actor_name = '')
     AND (NEW.ip = OLD.ip OR NEW.ip = '')
     AND (NEW.id, NEW.at, NEW.actor_type, NEW.actor_id, NEW.action, NEW.entity, NEW.entity_id)
         IS NOT DISTINCT FROM (OLD.id, OLD.at, OLD.actor_type, OLD.actor_id, OLD.action, OLD.entity, OLD.entity_id)
     AND NEW.details IS NOT DISTINCT FROM OLD.details THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'audit_log ist nur anfügbar (erlaubt: actor_name und ip leeren)';
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- Kunde gelöscht → personenbezogene Daten in seinen Shop-Anfragen entfernen (auch die interne Notiz).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION anonymize_member_orders() RETURNS trigger AS $$
BEGIN
  UPDATE orders
     SET customer_name = 'Gelöschter Kunde', customer_email = '', customer_phone = '', customer_note = '',
         internal_note = ''
   WHERE member_id = OLD.id;
  RETURN OLD;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- Slot-Zähler, Wochenliste und Dashboard filtern auf date allein (bookings_slot_idx führt mit course_id).
CREATE INDEX bookings_date_idx ON bookings (date);

-- +goose Down
DROP INDEX bookings_date_idx;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION anonymize_member_orders() RETURNS trigger AS $$
BEGIN
  UPDATE orders
     SET customer_name = 'Gelöschter Kunde', customer_email = '', customer_phone = '', customer_note = ''
   WHERE member_id = OLD.id;
  RETURN OLD;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_log_append_only() RETURNS trigger AS $$
BEGIN
  RAISE EXCEPTION 'audit_log ist nur anfügbar';
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd
