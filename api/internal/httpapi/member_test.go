package httpapi

import (
	"strings"
	"testing"
)

// Interne Felder dürfen nie in /api/member/me stehen; fremde Daten auch nicht.
func TestMemberMeHidesInternalData(t *testing.T) {
	env := memberEnv(t)
	m := env.member(t, "a@example.de")
	other := env.member(t, "b@example.de")
	id, oid := env.memberID(t, "a@example.de"), env.memberID(t, "b@example.de")

	env.exec(t, `UPDATE members SET notes = 'GEHEIM-NOTIZBLOCK-A', goal = 'Ziel A' WHERE id = $1`, id)
	env.exec(t, `UPDATE members SET notes = 'GEHEIM-NOTIZBLOCK-B' WHERE id = $1`, oid)
	env.exec(t, `INSERT INTO appointments (id, member_id, name, type, status, preferred_date, preferred_start, admin_note)
		VALUES ('ap1', $1, 'A', 'pt', 'requested', '2026-12-10', '10:00', 'GEHEIM-ADMINNOTE')`, id)
	env.exec(t, `INSERT INTO orders (id, member_id, customer_name, total, internal_note) VALUES ('o1', $1, 'A', 10, 'GEHEIM-INTERN')`, id)
	env.exec(t, `INSERT INTO order_items (order_id, pos, product_id, name, qty, price, sum) VALUES ('o1', 1, 'p1', 'Whey', 1, 10, 10)`)
	env.exec(t, `INSERT INTO orders (id, member_id, customer_name, total) VALUES ('o2', $1, 'B', 99)`, oid)
	env.exec(t, `INSERT INTO plans (id, member_id, title, start_date) VALUES ('pl1', $1, 'Plan A', '2026-11-01')`, id)
	env.exec(t, `INSERT INTO plans (id, member_id, title, start_date) VALUES ('pl2', $1, 'Plan B', '2026-11-01')`, oid)
	env.exec(t, `INSERT INTO measurements (id, member_id, date, weight) VALUES ('ms1', $1, '2026-11-02', 80.5)`, id)
	env.exec(t, `INSERT INTO checkups (id, member_id, date, screen, note) VALUES ('cu1', $1, '2026-11-19',
		'{"fuss1": {"flag": true, "note": "GEHEIM-PUNKTNOTIZ"}, "fuss2": {"flag": false, "note": "GEHEIM-OK"}, "schulter1": {"flag": true, "note": ""},
		  "_customerNote": {"flag": false, "note": "Bitte mobilisieren"}}', 'GEHEIM-CHECKUP-INTERN')`, id)
	env.exec(t, `INSERT INTO news (id, title, audience, member_ids, publish_at) VALUES
		('n1', 'Nur B', 'members', ARRAY[$1], '2026-12-01 08:00+01'), ('n2', 'Alle', 'all', '{}', '2026-12-01 08:00+01'),
		('n3', 'Später', 'all', '{}', '2026-12-05 08:00+01')`, oid)

	code, raw := env.doRaw(t, m, "GET", "/api/member/me", nil, nil)
	wantCode(t, "me", code, 200, string(raw))
	body := string(raw)
	for _, secret := range []string{"GEHEIM", "Plan B", "Nur B", `"o2"`, oid} {
		if strings.Contains(body, secret) {
			t.Fatalf("Antwort enthält %q: %s", secret, body)
		}
	}
	code, me := env.do(t, m, "GET", "/api/member/me", nil)
	wantCode(t, "me", code, 200, me)
	if mget(me, "member", "id") != id || mget(me, "member", "role") != "customer" {
		t.Fatalf("member: %v", me["member"])
	}
	if mget(me, "member", "notes") != nil || mget(me, "member", "goal") != nil {
		t.Fatalf("interne Stammdaten: %v", me["member"])
	}
	// Check-up: nur Flags (in Reihenfolge der Punkte) und Kunden-Notiz
	cu := mget(me, "checkups", 0)
	if mlen(me["checkups"]) != 1 || mget(cu, "customerNote") != "Bitte mobilisieren" || mlen(mget(cu, "flags")) != 2 ||
		mget(cu, "flags", 0) != "fuss1" || mget(cu, "flags", 1) != "schulter1" || mget(cu, "note") != nil || mget(cu, "screen") != nil {
		t.Fatalf("checkup: %v", cu)
	}
	if mlen(me["plans"]) != 1 || mlen(me["measurements"]) != 1 || mlen(me["orders"]) != 1 || mlen(me["appointments"]) != 1 {
		t.Fatalf("Listen: %v", me)
	}
	if mget(me, "orders", 0, "internalNote") != nil || mget(me, "appointments", 0, "adminNote") != nil {
		t.Fatalf("intern: %v", me)
	}
	if mlen(mget(me, "orders", 0, "items")) != 1 || mget(me, "measurements", 0, "weight") != 80.5 {
		t.Fatalf("Daten: %v", me)
	}
	if mlen(me["news"]) != 1 || mget(me, "news", 0, "id") != "n2" {
		t.Fatalf("news: %v", me["news"])
	}
	if mget(me, "recap", "currentWeek") != "2026-W49" || mlen(mget(me, "checkupPoints")) != 3 {
		t.Fatalf("recap/points: %v", me)
	}

	// B sieht nur B (inkl. seiner News)
	code, ob := env.do(t, other, "GET", "/api/member/me", nil)
	wantCode(t, "me B", code, 200, ob)
	if mget(ob, "member", "id") != oid || mlen(ob["plans"]) != 1 || mget(ob, "plans", 0, "title") != "Plan B" || mlen(ob["news"]) != 2 {
		t.Fatalf("B: %v", ob)
	}

	// anonym
	code, b := env.do(t, nil, "GET", "/api/member/me", nil)
	if code != 401 {
		t.Fatalf("anonym: %d %v", code, b)
	}
	// Admin-Cookie ersetzt keine Kunden-Sitzung
	adm := env.admin(t, "chef", roleOwner)
	if code, _ := env.do(t, adm, "GET", "/api/member/me", nil); code != 401 {
		t.Fatalf("admin an /member/me: %d", code)
	}
}

// Späte Absage zählt als teilgenommen (Konzept 04.12.2026).
func TestAttendedCountLateCancelCounts(t *testing.T) {
	env := memberEnv(t)
	m := env.member(t, "a@example.de")
	id := env.memberID(t, "a@example.de")
	add := func(date, status string, attended *bool, late bool) {
		t.Helper()
		cancelled := "NULL"
		if status == "cancelled" {
			cancelled = "now()"
		}
		env.exec(t, `INSERT INTO bookings (course_id, date, start_time, title, member_id, name, status, booked_by, attended, late_cancel, cancelled_at)
			VALUES ('c1', $1::date, '17:00', 'Kraft', $2, 'A', $3, 'member', $4, $5, `+cancelled+`)`, date, id, status, attended, late)
	}
	yes, no := true, false
	add("2026-12-01", "booked", nil, false)    // zählt (vorbei, nicht erfasst)
	add("2026-12-02", "booked", &yes, false)   // zählt
	add("2026-12-03", "booked", &no, false)    // nicht erschienen: zählt nicht
	add("2026-11-25", "cancelled", nil, true)  // späte Absage: zählt
	add("2026-11-26", "cancelled", nil, false) // rechtzeitig abgesagt: zählt nicht
	add("2026-12-04", "booked", nil, false)    // heute 17:00, noch nicht vorbei: zählt nicht
	add("2026-12-08", "booked", nil, false)    // Zukunft
	add("2026-10-01", "booked", nil, false)    // älter als 30 Tage
	env.exec(t, `INSERT INTO plans (id, member_id, title, start_date) VALUES ('pl1', $1, 'P', '2026-11-01')`, id)
	env.exec(t, `INSERT INTO training_logs (id, plan_id, day_id, date) VALUES ('lg1', 'pl1', 'd1', '2026-12-01'), ('lg2', 'pl1', 'd1', '2026-11-20')`)

	code, me := env.do(t, m, "GET", "/api/member/me", nil)
	wantCode(t, "me", code, 200, me)
	// 12-01 (Buchung + Log: ein Tag), 12-02, 11-25 (späte Absage), 11-20 (Log) = 4
	if me["attendedCount30d"] != 4.0 {
		t.Fatalf("attendedCount30d: %v", me["attendedCount30d"])
	}

	// Letzte Einheit in der Kundenliste: 12-02
	adm := env.admin(t, "trainer", roleTrainer)
	code, l := env.do(t, adm, "GET", "/api/admin/members", nil)
	wantCode(t, "liste", code, 200, l)
	if mget(l, "members", 0, "lastSession") != "2026-12-02" {
		t.Fatalf("lastSession: %v", l)
	}

	// Nur eine späte Absage → lastSession ist deren Datum
	m2 := env.member(t, "b@example.de")
	id2 := env.memberID(t, "b@example.de")
	env.exec(t, `INSERT INTO bookings (course_id, date, start_time, title, member_id, name, status, booked_by, late_cancel, cancelled_at)
		VALUES ('c1', '2026-11-27', '17:00', 'Kraft', $1, 'B', 'cancelled', 'member', true, now())`, id2)
	_, l = env.do(t, adm, "GET", "/api/admin/members", nil)
	found := false
	for _, r := range l["members"].([]any) {
		if mget(r, "email") == "b@example.de" {
			found = true
			if mget(r, "lastSession") != "2026-11-27" {
				t.Fatalf("lastSession B: %v", r)
			}
		}
	}
	if !found {
		t.Fatal("B fehlt")
	}
	_, me2 := env.do(t, m2, "GET", "/api/member/me", nil)
	if me2["attendedCount30d"] != 1.0 {
		t.Fatalf("B attended: %v", me2["attendedCount30d"])
	}

	// Recap-Sessions: die späte Absage dieser Woche zählt ebenfalls
	env.exec(t, `INSERT INTO bookings (course_id, date, start_time, title, member_id, name, status, booked_by, late_cancel, cancelled_at)
		VALUES ('c2', '2026-12-03', '08:00', 'Kraft', $1, 'B', 'cancelled', 'member', true, now())`, id2)
	code, rc := env.do(t, m2, "POST", "/api/member/recap", map[string]any{"answers": recapAnswers()})
	wantCode(t, "recap", code, 201, rc)
	if mget(rc, "current", "sessions") != 1.0 {
		t.Fatalf("recap sessions: %v", mget(rc, "current"))
	}
}
