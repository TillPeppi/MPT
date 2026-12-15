-- Rollen & Rechte (Chef/Trainer), Änderungsprotokoll (AD-0.3), Benachrichtigungs-Outbox,
-- Buchungsregeln aus dem Konzept vom 04.12.2026 (späte Absage zählt als teilgenommen).

-- +goose Up

-- owner = Chef (alle Rechte), trainer = Grundrechte + freigegebene Zusatzrechte.
ALTER TABLE admins
  ADD COLUMN role          text NOT NULL DEFAULT 'trainer' CHECK (role IN ('owner', 'trainer')),
  ADD COLUMN permissions   text[] NOT NULL DEFAULT '{}' CHECK (permissions <@ ARRAY['content', 'news', 'shop']::text[]),
  ADD COLUMN last_login_at timestamptz;

-- Bestehende Konten (vor Rollen) behalten volle Rechte.
UPDATE admins SET role = 'owner';

ALTER TABLE members
  -- Training selbst in der App eintragen (true) oder auf Papier, dann trägt der Trainer ein (false)
  ADD COLUMN self_tracking boolean NOT NULL DEFAULT true,
  ADD COLUMN last_login_at timestamptz;

-- Späte Absage (Kleingruppe < Frist): Platz wird frei, die Stunde zählt als teilgenommen.
ALTER TABLE bookings
  ADD COLUMN late_cancel boolean NOT NULL DEFAULT false,
  ADD CONSTRAINT bookings_late_cancel_check CHECK (NOT late_cancel OR status = 'cancelled');

-- Änderungsprotokoll: wer hat wann was geändert. Keine Fremdschlüssel, damit die Historie
-- auch nach dem Löschen eines Kontos lesbar bleibt. Inhalte von Gesundheitsdaten stehen
-- hier nie drin, nur Aktion, Objekt und Feldnamen.
CREATE TABLE audit_log (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  at         timestamptz NOT NULL DEFAULT now(),
  actor_type text NOT NULL CHECK (actor_type IN ('admin', 'member', 'system')),
  actor_id   text NOT NULL DEFAULT '',
  actor_name text NOT NULL DEFAULT '',
  action     text NOT NULL,
  entity     text NOT NULL,
  entity_id  text NOT NULL DEFAULT '',
  ip         text NOT NULL DEFAULT '',
  details    jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(details) = 'object')
);
CREATE INDEX audit_log_at_idx ON audit_log (at DESC);
CREATE INDEX audit_log_entity_idx ON audit_log (entity, entity_id, at DESC);

-- Protokoll ist nur anfügbar: UPDATE/DELETE werden abgewiesen (auch bei Fehlern im Code).
-- +goose StatementBegin
CREATE FUNCTION audit_log_append_only() RETURNS trigger AS $$
BEGIN
  RAISE EXCEPTION 'audit_log ist nur anfügbar';
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd
CREATE TRIGGER audit_log_no_update BEFORE UPDATE OR DELETE ON audit_log
  FOR EACH ROW EXECUTE FUNCTION audit_log_append_only();

-- Outbox für Mails/Push (Schritt 12 verschickt). Kunde gelöscht → Einträge weg.
CREATE TABLE notifications (
  id         text PRIMARY KEY DEFAULT new_id('nt'),
  member_id  text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  kind       text NOT NULL CHECK (kind IN ('waitlist_spot_free', 'booking_promoted', 'booking_cancelled',
                                           'appointment_confirmed', 'appointment_counter', 'appointment_declined',
                                           'invite')),
  payload    jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(payload) = 'object'),
  created_at timestamptz NOT NULL DEFAULT now(),
  sent_at    timestamptz
);
CREATE INDEX notifications_unsent_idx ON notifications (created_at) WHERE sent_at IS NULL;
CREATE INDEX notifications_member_idx ON notifications (member_id, created_at DESC);

-- +goose Down
DROP TABLE notifications;
DROP TRIGGER audit_log_no_update ON audit_log;
DROP FUNCTION audit_log_append_only();
DROP TABLE audit_log;
ALTER TABLE bookings DROP CONSTRAINT bookings_late_cancel_check, DROP COLUMN late_cancel;
ALTER TABLE members DROP COLUMN self_tracking, DROP COLUMN last_login_at;
ALTER TABLE admins DROP COLUMN role, DROP COLUMN permissions, DROP COLUMN last_login_at;
