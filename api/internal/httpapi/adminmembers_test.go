package httpapi

import (
	"strings"
	"testing"
)

func TestAdminMemberPermissions(t *testing.T) {
	env := memberEnv(t)
	owner := env.admin(t, "chef", roleOwner)
	trainer := env.admin(t, "trainer", roleTrainer)
	cust := env.member(t, "a@example.de")
	id := env.memberID(t, "a@example.de")
	base := "/api/admin/members/" + id

	// anonym und Kunde: 401 überall
	for _, c := range []*client{nil, cust} {
		for _, r := range [][2]string{
			{"GET", "/api/admin/members"}, {"POST", "/api/admin/members"}, {"GET", base}, {"PUT", base},
			{"POST", base + "/invite"}, {"POST", base + "/plans"}, {"DELETE", base + "/plans/x"},
			{"DELETE", base}, {"GET", base + "/export"}, {"GET", "/api/admin/dashboard"},
		} {
			if code, b := env.do(t, c, r[0], r[1], map[string]any{}); code != 401 {
				t.Fatalf("%s %s anonym/Kunde: %d %v", r[0], r[1], code, b)
			}
		}
	}

	// Trainer: lesen und bearbeiten ja
	for _, r := range [][2]string{{"GET", "/api/admin/members"}, {"GET", base}, {"GET", "/api/admin/dashboard"}} {
		if code, b := env.do(t, trainer, r[0], r[1], nil); code != 200 {
			t.Fatalf("Trainer %s %s: %d %v", r[0], r[1], code, b)
		}
	}
	if code, b := env.do(t, trainer, "PUT", base, map[string]any{"goal": "Kraft"}); code != 200 {
		t.Fatalf("Trainer PUT: %d %v", code, b)
	}
	code, b := env.do(t, trainer, "POST", "/api/admin/members", map[string]any{"name": "Neu", "email": "neu@example.de"})
	wantCode(t, "Trainer legt an", code, 201, b)
	code, b = env.do(t, trainer, "POST", base+"/invite", nil)
	wantCode(t, "Trainer lädt ein", code, 200, b)
	code, b = env.do(t, trainer, "POST", base+"/measurements", map[string]any{"date": "2026-12-01", "weight": 80})
	wantCode(t, "Trainer Messung", code, 201, b)

	// Trainer: löschen und exportieren nein (403), nichts passiert
	code, b = env.do(t, trainer, "DELETE", base, nil)
	if code != 403 {
		t.Fatalf("Trainer DELETE: %d %v", code, b)
	}
	code, b = env.do(t, trainer, "GET", base+"/export", nil)
	if code != 403 {
		t.Fatalf("Trainer export: %d %v", code, b)
	}
	if env.count(t, `SELECT count(*) FROM members WHERE id = $1`, id) != 1 {
		t.Fatal("Kunde wurde gelöscht")
	}
	// Chef: ja
	code, b = env.do(t, owner, "GET", base+"/export", nil)
	wantCode(t, "Chef export", code, 200, b)
	code, b = env.do(t, owner, "DELETE", base, nil)
	wantCode(t, "Chef löscht", code, 200, b)
	if code, _ := env.do(t, owner, "GET", base, nil); code != 404 {
		t.Fatalf("nach Löschen: %d", code)
	}
}

func TestAdminMemberCreateUpdateValidation(t *testing.T) {
	env := memberEnv(t)
	adm := env.admin(t, "trainer", roleTrainer)

	code, b := env.do(t, adm, "POST", "/api/admin/members", map[string]any{"name": "Lena Berger", "email": " Lena@Example.DE ", "tariff": "pt", "groups": []string{"Gruppe-A", "gruppe-a", "x"}})
	wantCode(t, "anlegen", code, 201, b)
	id := b["id"].(string)
	if !strings.HasPrefix(id, "m_") {
		t.Fatalf("id: %s", id)
	}
	code, d := env.do(t, adm, "GET", "/api/admin/members/"+id, nil)
	wantCode(t, "lesen", code, 200, d)
	if mget(d, "member", "email") != "lena@example.de" || mget(d, "member", "tariff") != "pt" || mlen(mget(d, "member", "groups")) != 2 ||
		mget(d, "member", "hasPassword") != false || mget(d, "member", "active") != true {
		t.Fatalf("member: %v", d["member"])
	}

	// Duplikat (auch mit anderer Schreibweise) → 409
	code, b = env.do(t, adm, "POST", "/api/admin/members", map[string]any{"name": "X", "email": "LENA@example.de"})
	if code != 409 || b["error"] != "Diese E-Mail-Adresse wird schon von einem anderen Kunden verwendet." {
		t.Fatalf("Duplikat: %d %v", code, b)
	}
	other := env.member(t, "b@example.de")
	_ = other
	oid := env.memberID(t, "b@example.de")
	code, b = env.do(t, adm, "PUT", "/api/admin/members/"+oid, map[string]any{"email": "lena@example.de"})
	if code != 409 {
		t.Fatalf("Update-Duplikat: %d %v", code, b)
	}

	bad := []struct {
		name string
		body map[string]any
		want string
	}{
		{"ohne E-Mail", map[string]any{"name": "X"}, "Name und E-Mail sind Pflichtfelder."},
		{"E-Mail ungültig", map[string]any{"name": "X", "email": "kein-mail"}, "Bitte gib eine gültige E-Mail-Adresse an."},
		{"Name leer", map[string]any{"name": "  ", "email": "x@example.de"}, "Name ist ein Pflichtfeld."},
		{"Name zu lang", map[string]any{"name": strings.Repeat("a", 121), "email": "x@example.de"}, "Name ist zu lang."},
		{"Telefon", map[string]any{"name": "X", "email": "x@example.de", "phone": "abc"}, "Bitte gib eine gültige Telefonnummer an."},
		{"Datum", map[string]any{"name": "X", "email": "x@example.de", "birthday": "2026-02-30"}, "Geburtsdatum: bitte ein gültiges Datum angeben."},
		{"Tarif", map[string]any{"name": "X", "email": "x@example.de", "tariff": "a b"}, "Bitte wähle einen Tarif."},
		{"Gruppen", map[string]any{"name": "X", "email": "x@example.de", "groups": []string{"a b"}}, "Gruppen dürfen nur Buchstaben, Ziffern und Bindestriche enthalten."},
		{"Testphase", map[string]any{"name": "X", "email": "x@example.de", "trialStart": "2026-12-10", "trialEnd": "2026-12-01"}, "Das Ende der Testphase liegt vor dem Beginn."},
	}
	for _, tt := range bad {
		code, b := env.do(t, adm, "POST", "/api/admin/members", tt.body)
		if code != 400 || b["error"] != tt.want {
			t.Errorf("%s: erwartet 400 %q, bekam %d %v", tt.name, tt.want, code, b)
		}
	}
	if n := env.count(t, `SELECT count(*) FROM members`); n != 2 {
		t.Fatalf("Mitglieder: %d", n)
	}
}

// Mit der Body-Schlüssel-Middleware: null löscht ein Datum, fehlende Felder bleiben unverändert.
func TestAdminMemberUpdatePresence(t *testing.T) {
	env := memberEnv(t)
	adm := env.admin(t, "trainer", roleTrainer)
	env.member(t, "a@example.de")
	id := env.memberID(t, "a@example.de")
	env.exec(t, `UPDATE members SET birthday = '1990-05-05', next_measurement_due = '2026-12-17', notes = 'n', trial_end = '2026-12-31' WHERE id = $1`, id)

	code, b := env.do(t, adm, "PUT", "/api/admin/members/"+id, `{"nextMeasurementDue": null}`)
	wantCode(t, "null", code, 200, b)
	_, d := env.do(t, adm, "GET", "/api/admin/members/"+id, nil)
	if mget(d, "member", "nextMeasurementDue") != nil || mget(d, "member", "birthday") != "1990-05-05" ||
		mget(d, "member", "notes") != "n" || mget(d, "member", "trialEnd") != "2026-12-31" {
		t.Fatalf("nach null: %v", d["member"])
	}
	code, b = env.do(t, adm, "PUT", "/api/admin/members/"+id, `{"birthday": "", "notes": "neu", "nextMeasurementDue": "2027-01-10"}`)
	wantCode(t, "leer", code, 200, b)
	_, d = env.do(t, adm, "GET", "/api/admin/members/"+id, nil)
	if mget(d, "member", "birthday") != nil || mget(d, "member", "notes") != "neu" || mget(d, "member", "nextMeasurementDue") != "2027-01-10" {
		t.Fatalf("nach leer: %v", d["member"])
	}
	// Deaktivieren beendet die Sitzungen des Kunden
	cust := anon()
	if code, _ := env.do(t, cust, "POST", "/api/member/login", map[string]any{"email": "a@example.de", "pass": testPassword}); code != 200 {
		t.Fatal("login")
	}
	if code, _ := env.do(t, adm, "PUT", "/api/admin/members/"+id, map[string]any{"active": false}); code != 200 {
		t.Fatal("deaktivieren")
	}
	if env.count(t, `SELECT count(*) FROM member_sessions WHERE member_id = $1`, id) != 0 {
		t.Fatal("Sitzungen übrig")
	}
	if code, _ := env.do(t, adm, "PUT", "/api/admin/members/nope", map[string]any{"goal": "x"}); code != 404 {
		t.Fatalf("unbekannt: %d", code)
	}
	// Protokoll: nur Feldnamen
	var details string
	if err := env.pool.QueryRow(t.Context(), `SELECT details::text FROM audit_log WHERE action = 'member.update' ORDER BY id LIMIT 1`).Scan(&details); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(details, "nextMeasurementDue") || strings.Contains(details, "2027") {
		t.Fatalf("Protokoll: %s", details)
	}
}

func TestMemberInviteTokenWorks(t *testing.T) {
	env := memberEnv(t)
	adm := env.admin(t, "trainer", roleTrainer)
	cust := env.member(t, "a@example.de")
	id := env.memberID(t, "a@example.de")

	code, b := env.do(t, adm, "POST", "/api/admin/members/"+id+"/invite", nil)
	wantCode(t, "invite", code, 200, b)
	tok, _ := b["token"].(string)
	if len(tok) < 20 || b["expiresAt"] == nil {
		t.Fatalf("antwort: %v", b)
	}
	// nur der Hash ist gespeichert, Klartext nirgends (auch nicht in der Outbox oder im Protokoll)
	if env.count(t, `SELECT count(*) FROM members WHERE invite_hash = $1`, tok) != 0 {
		t.Fatal("Klartext-Token gespeichert")
	}
	if env.count(t, `SELECT count(*) FROM members WHERE id = $1 AND invite_hash IS NOT NULL AND invite_expires_at > now() + interval '6 days'`, id) != 1 {
		t.Fatal("Hash/Ablauf nicht gesetzt")
	}
	if env.count(t, `SELECT count(*) FROM notifications WHERE member_id = $1 AND kind = 'invite' AND payload::text NOT LIKE '%' || $2 || '%'`, id, tok) != 1 {
		t.Fatal("Outbox-Eintrag fehlt oder enthält den Token")
	}
	if env.count(t, `SELECT count(*) FROM audit_log WHERE details::text LIKE '%' || $1 || '%'`, tok) != 0 {
		t.Fatal("Token im Protokoll")
	}
	// alte Sitzung bleibt bis zur Aktivierung
	if code, _ := env.do(t, cust, "GET", "/api/member/me", nil); code != 200 {
		t.Fatalf("alte Sitzung nach Einladung: %d", code)
	}
	// Einladungsseite und Aktivierung
	code, b = env.do(t, anon(), "GET", "/api/member/invite?token="+tok, nil)
	if code != 200 || b["email"] != "a@example.de" {
		t.Fatalf("invite lesen: %d %v", code, b)
	}
	if mget(mustDecode(t, env, adm, id), "member", "inviteOpen") != true {
		t.Fatal("inviteOpen")
	}
	neu := anon()
	code, b = env.do(t, neu, "POST", "/api/member/activate", map[string]any{"token": tok, "pass": "NeuesPasswort-2026!"})
	wantCode(t, "aktivieren", code, 200, b)
	if code, _ := env.do(t, neu, "GET", "/api/member/me", nil); code != 200 {
		t.Fatalf("neue Sitzung: %d", code)
	}
	if code, _ := env.do(t, cust, "GET", "/api/member/me", nil); code != 401 {
		t.Fatalf("alte Sitzung nach Aktivierung: %d", code)
	}
	if code, _ := env.do(t, anon(), "POST", "/api/member/login", map[string]any{"email": "a@example.de", "pass": "NeuesPasswort-2026!"}); code != 200 {
		t.Fatalf("Login mit neuem Passwort: %d", code)
	}
	// Token ist verbraucht
	if code, _ := env.do(t, anon(), "POST", "/api/member/activate", map[string]any{"token": tok, "pass": "AnderesPasswort-2026!"}); code != 400 {
		t.Fatalf("zweite Aktivierung: %d", code)
	}
	if mget(mustDecode(t, env, adm, id), "member", "inviteOpen") != false {
		t.Fatal("inviteOpen nach Aktivierung")
	}
	if code, _ := env.do(t, adm, "POST", "/api/admin/members/nope/invite", nil); code != 404 {
		t.Fatalf("unbekannt: %d", code)
	}
}

func mustDecode(t *testing.T, env *testEnv, adm *client, id string) map[string]any {
	t.Helper()
	code, d := env.do(t, adm, "GET", "/api/admin/members/"+id, nil)
	wantCode(t, "detail", code, 200, d)
	return d
}

func TestDeleteMemberAnonymizesOrders(t *testing.T) {
	env := memberEnv(t)
	owner := env.admin(t, "chef", roleOwner)
	env.member(t, "weg@example.de")
	env.member(t, "bleibt@example.de")
	id, other := env.memberID(t, "weg@example.de"), env.memberID(t, "bleibt@example.de")

	env.exec(t, `INSERT INTO orders (id, member_id, customer_name, customer_email, customer_phone, customer_note, total)
		VALUES ('o1', $1, 'Weg Weg', 'weg@example.de', '0171', 'Notiz', 10)`, id)
	env.exec(t, `INSERT INTO order_items (order_id, pos, product_id, name, qty, price, sum) VALUES ('o1', 1, 'p1', 'Whey', 1, 10, 10)`)
	env.exec(t, `INSERT INTO bookings (course_id, date, start_time, title, member_id, name, status, booked_by, participants)
		VALUES ('c1', '2026-12-01', '17:00', 'Kraft', $1, 'Weg', 'booked', 'member', '[]'),
		       ('c1', '2026-12-02', '17:00', 'Kraft', $2, 'Bleibt', 'booked', 'member',
		        jsonb_build_array(jsonb_build_object('name', 'Weg Weg', 'memberId', $1::text), jsonb_build_object('name', 'Gast')))`, id, other)
	env.exec(t, `INSERT INTO plans (id, member_id, title, start_date) VALUES ('pl1', $1, 'P', '2026-11-01')`, id)
	env.exec(t, `INSERT INTO measurements (member_id, date, weight) VALUES ($1, '2026-11-01', 80)`, id)
	env.exec(t, `INSERT INTO recaps (member_id, week, week_start, answers, sessions, components, score) VALUES ($1, '2026-W48', '2026-11-23', '{}', 1, '{}', 50)`, id)
	env.exec(t, `INSERT INTO news (id, title, audience, member_ids) VALUES ('n1', 'x', 'members', ARRAY[$1, $2])`, id, other)
	env.exec(t, `INSERT INTO courses (id, day, start_time, title, spots, allowed_member_ids) VALUES ('c1', 1, '17:00', 'Kraft', 6, ARRAY[$1, $2])`, id, other)

	code, b := env.do(t, owner, "DELETE", "/api/admin/members/"+id, nil)
	wantCode(t, "löschen", code, 200, b)

	if env.count(t, `SELECT count(*) FROM members WHERE id = $1`, id) != 0 {
		t.Fatal("Kunde noch da")
	}
	for _, q := range []string{
		`SELECT count(*) FROM bookings WHERE member_id = '%s'`, `SELECT count(*) FROM plans WHERE member_id = '%s'`,
		`SELECT count(*) FROM measurements WHERE member_id = '%s'`, `SELECT count(*) FROM recaps WHERE member_id = '%s'`,
	} {
		if n := env.count(t, strings.Replace(q, "%s", id, 1)); n != 0 {
			t.Fatalf("Reste: %s → %d", q, n)
		}
	}
	// Bestellung bleibt, ohne Personenbezug
	var name, email, phone, note string
	var member *string
	if err := env.pool.QueryRow(t.Context(), `SELECT customer_name, customer_email, customer_phone, customer_note, member_id FROM orders WHERE id = 'o1'`).
		Scan(&name, &email, &phone, &note, &member); err != nil {
		t.Fatalf("Bestellung weg: %v", err)
	}
	if name != "Gelöschter Kunde" || email != "" || phone != "" || note != "" || member != nil {
		t.Fatalf("nicht anonymisiert: %q %q %q %q %v", name, email, phone, note, member)
	}
	if env.count(t, `SELECT count(*) FROM order_items WHERE order_id = 'o1'`) != 1 {
		t.Fatal("Positionen fehlen")
	}
	// Verweise in Zielgruppen und als weitere Person sind entfernt
	if env.count(t, `SELECT count(*) FROM news WHERE $1 = ANY(member_ids)`, id) != 0 || env.count(t, `SELECT count(*) FROM courses WHERE $1 = ANY(allowed_member_ids)`, id) != 0 {
		t.Fatal("ID in News/Kursen übrig")
	}
	var parts string
	if err := env.pool.QueryRow(t.Context(), `SELECT participants::text FROM bookings WHERE member_id = $1`, other).Scan(&parts); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(parts, "Weg Weg") || strings.Contains(parts, id) || !strings.Contains(parts, "Gast") {
		t.Fatalf("participants: %s", parts)
	}
	// Protokoll: Eintrag nur mit ID, ohne personenbezogene Inhalte
	var entity, entityID, details string
	if err := env.pool.QueryRow(t.Context(), `SELECT entity, entity_id, details::text FROM audit_log WHERE action = 'member.delete'`).Scan(&entity, &entityID, &details); err != nil {
		t.Fatal(err)
	}
	if entity != "member" || entityID != id || details != "{}" {
		t.Fatalf("Protokoll: %s %s %s", entity, entityID, details)
	}
	if env.count(t, `SELECT count(*) FROM audit_log WHERE details::text ILIKE '%weg@example%' OR details::text LIKE '%Weg Weg%'`) != 0 {
		t.Fatal("personenbezogene Daten im Protokoll")
	}
	if code, _ := env.do(t, owner, "DELETE", "/api/admin/members/"+id, nil); code != 404 {
		t.Fatalf("zweites Löschen: %d", code)
	}
}

func TestExportMemberHasNoHashes(t *testing.T) {
	env := memberEnv(t)
	owner := env.admin(t, "chef", roleOwner)
	trainer := env.admin(t, "trainer", roleTrainer)
	env.member(t, "a@example.de")
	id := env.memberID(t, "a@example.de")
	code, b := env.do(t, trainer, "POST", "/api/admin/members/"+id+"/invite", nil)
	wantCode(t, "invite", code, 200, b)
	env.exec(t, `UPDATE members SET notes = 'Interne Notiz' WHERE id = $1`, id)
	code, _ = env.do(t, trainer, "POST", "/api/admin/members/"+id+"/plans", map[string]any{"title": "Plan", "start": "2026-11-01", "days": []any{}})
	wantCode(t, "plan", code, 201, nil)

	code, raw := env.doRaw(t, owner, "GET", "/api/admin/members/"+id+"/export", nil, nil)
	wantCode(t, "export", code, 200, string(raw))
	body := string(raw)
	var hash string
	if err := env.pool.QueryRow(t.Context(), `SELECT password_hash FROM members WHERE id = $1`, id).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	var inv string
	_ = env.pool.QueryRow(t.Context(), `SELECT invite_hash FROM members WHERE id = $1`, id).Scan(&inv)
	if strings.Contains(body, hash) || strings.Contains(body, inv) || strings.Contains(strings.ToLower(body), "passwordhash") || strings.Contains(strings.ToLower(body), "invitehash") || strings.Contains(body, "password_hash") {
		t.Fatalf("Export enthält Hash: %s", body)
	}
	for _, want := range []string{"Interne Notiz", "a@example.de", `"plaene"`, `"buchungen"`, `"shopAnfragen"`, `"recaps"`, `"messungen"`, `"checkups"`, `"termine"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("Export ohne %q: %s", want, body)
		}
	}
	if env.count(t, `SELECT count(*) FROM audit_log WHERE action = 'member.export' AND entity_id = $1`, id) != 1 {
		t.Fatal("Export nicht protokolliert")
	}
}
