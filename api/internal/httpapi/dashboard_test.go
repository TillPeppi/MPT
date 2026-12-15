package httpapi

import (
	"strings"
	"testing"
)

func TestAdminDashboard(t *testing.T) {
	env := memberEnv(t) // Freitag 2026-12-04
	trainer := env.admin(t, "trainer", roleTrainer, "shop")
	plain := env.admin(t, "plain", roleTrainer)
	env.member(t, "a@example.de")
	env.member(t, "b@example.de")
	a, b := env.memberID(t, "a@example.de"), env.memberID(t, "b@example.de")

	env.exec(t, `INSERT INTO courses (id, day, start_time, title, trainer, spots) VALUES
		('c_fr2', 5, '18:00', 'Abend', 'Tim', 6), ('c_fr1', 5, '08:00', 'Morgen', 'Anna', 6), ('c_mo', 1, '08:00', 'Montag', 'X', 6)`)
	env.exec(t, `INSERT INTO slot_overrides (course_id, date, spots) VALUES ('c_fr1', '2026-12-04', 3)`)
	env.exec(t, `INSERT INTO bookings (course_id, date, start_time, title, member_id, name, status, booked_by) VALUES
		('c_fr1', '2026-12-04', '08:00', 'Morgen', $1, 'A', 'booked', 'member'),
		('c_fr1', '2026-12-04', '08:00', 'Morgen', $2, 'B', 'waitlist', 'member'),
		('c_fr1', '2026-12-11', '08:00', 'Morgen', $1, 'A', 'booked', 'member')`, a, b)
	env.exec(t, `INSERT INTO appointments (id, member_id, name, type, status, preferred_date, preferred_start, admin_note, declined_by) VALUES
		('ap1', $1, 'A', 'pt', 'requested', '2026-12-10', '10:00', 'intern', NULL), ('ap2', $1, 'A', 'pt', 'declined', '2026-12-10', '10:00', '', 'admin')`, a)
	env.exec(t, `INSERT INTO orders (id, member_id, customer_name, total, status) VALUES ('o1', $1, 'A', 10, 'neu'), ('o2', $1, 'A', 5, 'bereit')`, a)
	env.exec(t, `INSERT INTO order_items (order_id, pos, product_id, name, qty, price, sum) VALUES ('o1', 1, 'p1', 'Whey', 1, 10, 10)`)
	env.exec(t, `UPDATE members SET next_measurement_due = '2026-12-08' WHERE id = $1`, a)
	env.exec(t, `UPDATE members SET next_measurement_due = '2026-12-20' WHERE id = $1`, b)

	code, d := env.do(t, trainer, "GET", "/api/admin/dashboard", nil)
	wantCode(t, "dashboard", code, 200, d)
	if d["today"] != "2026-12-04" || mlen(d["todayBookings"]) != 2 {
		t.Fatalf("heute: %v", d)
	}
	first := mget(d, "todayBookings", 0)
	if mget(first, "courseId") != "c_fr1" || mget(first, "booked") != 1.0 || mget(first, "waitlist") != 1.0 || mget(first, "spots") != 3.0 ||
		mget(first, "start") != "08:00" || mget(first, "trainer") != "Anna" || mget(first, "closed") != false {
		t.Fatalf("Kurs 1: %v", first)
	}
	if mget(d, "todayBookings", 1, "spots") != 6.0 || mget(d, "todayBookings", 1, "booked") != 0.0 {
		t.Fatalf("Kurs 2: %v", mget(d, "todayBookings", 1))
	}
	if mlen(d["openAppointments"]) != 1 || mget(d, "openAppointments", 0, "id") != "ap1" || mlen(d["newOrders"]) != 1 || mget(d, "newOrders", 0, "id") != "o1" {
		t.Fatalf("offen: %v", d)
	}
	if mlen(mget(d, "newOrders", 0, "items")) != 1 {
		t.Fatalf("Positionen: %v", d["newOrders"])
	}
	// ohne Recht „shop“ keine Shop-Anfragen im Dashboard (leere Liste statt null)
	code, raw0 := env.doRaw(t, plain, "GET", "/api/admin/dashboard", nil, nil)
	if code != 200 || !strings.Contains(string(raw0), `"newOrders":[]`) || strings.Contains(string(raw0), "internalNote") {
		t.Fatalf("trainer ohne shop: %d %s", code, raw0)
	}
	if mlen(d["measurementsDue"]) != 1 || mget(d, "measurementsDue", 0, "memberId") != a || mget(d, "measurementsDue", 0, "due") != "2026-12-08" {
		t.Fatalf("Messungen: %v", d["measurementsDue"])
	}
	// geschlossener Tag
	env.exec(t, `UPDATE site_settings SET settings = jsonb_set(settings, '{hours,exceptions}', '[{"date":"2026-12-04","closed":true}]')`)
	_, d = env.do(t, trainer, "GET", "/api/admin/dashboard", nil)
	if mget(d, "todayBookings", 0, "closed") != true {
		t.Fatalf("closed: %v", d["todayBookings"])
	}
	// leere Listen sind [] statt null
	env.exec(t, `DELETE FROM appointments; DELETE FROM orders; DELETE FROM courses; UPDATE members SET next_measurement_due = NULL`)
	code, raw := env.doRaw(t, trainer, "GET", "/api/admin/dashboard", nil, nil)
	wantCode(t, "leer", code, 200, string(raw))
	for _, k := range []string{`"todayBookings":[]`, `"openAppointments":[]`, `"newOrders":[]`, `"measurementsDue":[]`} {
		if !strings.Contains(string(raw), k) {
			t.Fatalf("%s fehlt: %s", k, raw)
		}
	}
}
