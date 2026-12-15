package httpapi

import (
	"strings"
	"testing"
)

// Löschen: Protokoll des Kunden verliert Name und IP, passende Kontaktanfragen und die interne Notiz der Bestellung gehen.
func TestDeleteMemberErasesAuditContactsAndNotes(t *testing.T) {
	env := memberEnv(t)
	owner := env.admin(t, "chef", roleOwner)
	env.member(t, "weg@example.de")
	id := env.memberID(t, "weg@example.de")

	env.exec(t, `INSERT INTO audit_log (actor_type, actor_id, actor_name, action, entity, entity_id, ip) VALUES
		('member', $1, 'Kunde weg@example.de', 'member.profile', 'member', $1, '192.0.2.10'),
		('member', 'anderer', 'Anderer', 'member.profile', 'member', 'anderer', '192.0.2.11')`, id)
	env.exec(t, `INSERT INTO contact_messages (form_id, fields, ip) VALUES
		('allgemein', '{"Name":"Weg","E-Mail":"WEG@Example.de","Nachricht":"Hallo"}', '192.0.2.10'),
		('allgemein', '{"Name":"Jemand","E-Mail":"x@example.de","Nachricht":"Schreibt an weg@example.de"}', '192.0.2.12'),
		('allgemein', '{"Name":"Anderer","E-Mail":"y@example.de"}', '192.0.2.13')`)
	env.exec(t, `INSERT INTO orders (id, member_id, customer_name, total, internal_note) VALUES ('o1', $1, 'Weg', 10, 'Kunde Weg Weg zahlt bar')`, id)

	// Export enthält Protokoll und passende Kontaktanfragen
	code, raw := env.doRaw(t, owner, "GET", "/api/admin/members/"+id+"/export", nil, nil)
	wantCode(t, "export", code, 200, string(raw))
	body := string(raw)
	for _, want := range []string{`"protokoll"`, `"kontaktanfragen"`, "192.0.2.10", "Kunde weg@example.de", "WEG@Example.de", "Schreibt an weg@example.de"} {
		if !strings.Contains(body, want) {
			t.Fatalf("Export ohne %q: %s", want, body)
		}
	}
	if strings.Contains(body, "y@example.de") || strings.Contains(body, "192.0.2.11") {
		t.Fatalf("Export enthält fremde Daten: %s", body)
	}

	code, b := env.do(t, owner, "DELETE", "/api/admin/members/"+id, nil)
	wantCode(t, "löschen", code, 200, b)

	if n := env.count(t, `SELECT count(*) FROM audit_log WHERE actor_id = $1 AND actor_name = '' AND ip = ''`, id); n != 1 {
		t.Fatalf("Protokoll nicht pseudonymisiert: %d", n)
	}
	if n := env.count(t, `SELECT count(*) FROM audit_log WHERE actor_name = 'Anderer' AND ip = '192.0.2.11'`); n != 1 {
		t.Fatalf("fremdes Protokoll verändert: %d", n)
	}
	if n := env.count(t, `SELECT count(*) FROM contact_messages`); n != 1 {
		t.Fatalf("Kontaktanfragen übrig: %d", n)
	}
	if n := env.count(t, `SELECT count(*) FROM contact_messages WHERE form_id = 'allgemein' AND ip = '192.0.2.13'`); n != 1 {
		t.Fatal("falsche Kontaktanfrage gelöscht")
	}
	if n := env.count(t, `SELECT count(*) FROM orders WHERE id = 'o1' AND internal_note = '' AND customer_name = 'Gelöschter Kunde'`); n != 1 {
		t.Fatal("interne Notiz nicht entfernt")
	}
}

// Das Protokoll bleibt nur anfügbar: nur actor_name und ip dürfen (auf ”) geleert werden.
func TestAuditLogTriggerAllowsOnlyAnonymizing(t *testing.T) {
	env := newEnv(t)
	env.exec(t, `INSERT INTO audit_log (actor_type, actor_id, actor_name, action, entity, entity_id, ip, details)
		VALUES ('member', 'm1', 'Name', 'x.y', 'member', 'm1', '192.0.2.1', '{"a":1}')`)
	for name, sql := range map[string]string{
		"delete":        `DELETE FROM audit_log`,
		"action":        `UPDATE audit_log SET action = 'z'`,
		"details":       `UPDATE audit_log SET details = '{}'`,
		"actor_id":      `UPDATE audit_log SET actor_id = 'm2'`,
		"name fremd":    `UPDATE audit_log SET actor_name = 'Anderer'`,
		"ip fremd":      `UPDATE audit_log SET ip = '10.0.0.1'`,
		"leeren+action": `UPDATE audit_log SET actor_name = '', action = 'z'`,
	} {
		if _, err := env.pool.Exec(t.Context(), sql); err == nil {
			t.Errorf("%s: sollte abgewiesen werden", name)
		}
	}
	if _, err := env.pool.Exec(t.Context(), `UPDATE audit_log SET actor_name = '', ip = ''`); err != nil {
		t.Fatalf("Leeren von Name/IP sollte erlaubt sein: %v", err)
	}
	if n := env.count(t, `SELECT count(*) FROM audit_log WHERE actor_name = '' AND ip = '' AND action = 'x.y' AND details = '{"a":1}'`); n != 1 {
		t.Fatal("Zeile nach dem Leeren nicht wie erwartet")
	}
}

func TestDeleteOldContactMessages(t *testing.T) {
	env := newEnv(t)
	env.exec(t, `INSERT INTO contact_messages (form_id, fields, created_at) VALUES
		('a', '{}', now() - interval '181 days'), ('b', '{}', now() - interval '10 days')`)
	if err := env.srv.q.DeleteOldContactMessages(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := env.count(t, `SELECT count(*) FROM contact_messages WHERE form_id = 'b'`); n != 1 || env.count(t, `SELECT count(*) FROM contact_messages`) != 1 {
		t.Fatal("Aufbewahrung: falsche Zeilen gelöscht")
	}
}

func TestOrderLimitOpenPerMember(t *testing.T) {
	env := newEnv(t)
	contentFixture(t, env)
	m := env.member(t, "k@example.de")
	id := env.memberID(t, "k@example.de")
	for i := 0; i < shopMaxOpenOrders; i++ {
		st := []string{"neu", "bestaetigt", "bereit"}[i%3]
		env.exec(t, `INSERT INTO orders (member_id, customer_name, total, status) VALUES ($1, 'K', 1, $2)`, id, st)
	}
	order := map[string]any{"consent": true, "items": []any{map[string]any{"productId": "p4", "qty": 1}}}
	code, b := env.do(t, m, "POST", "/api/order", order)
	if code != 429 || b["error"] != "Zu viele offene Anfragen." {
		t.Fatalf("Limit: %d %v", code, b)
	}
	// abgeschlossene zählen nicht
	env.exec(t, `UPDATE orders SET status = 'abgeholt' WHERE id = (SELECT id FROM orders WHERE member_id = $1 LIMIT 1)`, id)
	if code, b := env.do(t, m, "POST", "/api/order", order); code != 200 {
		t.Fatalf("nach Abschluss: %d %v", code, b)
	}
}

func TestAcceptCounterInThePast(t *testing.T) {
	env := memberEnv(t) // Freitag 2026-12-04
	m := env.member(t, "m@example.de")
	id := env.memberID(t, "m@example.de")
	env.exec(t, `INSERT INTO appointments (id, member_id, name, type, status, preferred_date, preferred_start, proposal_date, proposal_start)
		VALUES ('past', $1, 'M', 'pt', 'counter', '2026-12-01', '10:00', '2026-12-03', '10:00'),
		       ('future', $1, 'M', 'pt', 'counter', '2026-12-01', '10:00', '2026-12-10', '10:00')`, id)
	code, b := env.do(t, m, "POST", "/api/member/appointments/respond", map[string]any{"id": "past", "action": "accept"})
	if code != 400 {
		t.Fatalf("vergangener Vorschlag: %d %v", code, b)
	}
	if env.count(t, `SELECT count(*) FROM appointments WHERE id = 'past' AND status = 'counter'`) != 1 {
		t.Fatal("Status verändert")
	}
	// Ablehnen bleibt möglich, Zukunft annehmbar
	if code, b := env.do(t, m, "POST", "/api/member/appointments/respond", map[string]any{"id": "future", "action": "accept"}); code != 200 {
		t.Fatalf("zukünftiger Vorschlag: %d %v", code, b)
	}
	if code, b := env.do(t, m, "POST", "/api/member/appointments/respond", map[string]any{"id": "past", "action": "decline"}); code != 200 {
		t.Fatalf("ablehnen: %d %v", code, b)
	}
}
