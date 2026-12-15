package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"
)

// bkFx: Testaufbau mit festem Datum. Montag 2030-06-03 10:00 Studio-Zeit, Kurs "co_t" mittwochs 18:00 mit 3 Plätzen.
type bkFx struct {
	env  *testEnv
	loc  *time.Location
	mon  time.Time // Montag, 00:00 Studio-Zeit
	wed  string    // Datum des ersten Kurstermins
	wed2 string    // eine Woche später
}

func newBkFx(t *testing.T, spots int) *bkFx {
	t.Helper()
	env := newEnv(t)
	loc := env.srv.loc
	mon := time.Date(2030, 6, 3, 0, 0, 0, 0, loc)
	if mon.Weekday() != time.Monday {
		t.Fatalf("Testdatum ist kein Montag: %v", mon.Weekday())
	}
	env.setNow(mon.Add(10 * time.Hour))
	env.exec(t, `INSERT INTO courses (id, day, start_time, end_time, title, trainer, category, spots)
		VALUES ('co_t', 3, '18:00', '19:00', 'Kleingruppe', 'Anna', 'Kleingruppe', $1)`, spots)
	return &bkFx{env: env, loc: loc, mon: mon, wed: mon.AddDate(0, 0, 2).Format(time.DateOnly), wed2: mon.AddDate(0, 0, 9).Format(time.DateOnly)}
}

// at setzt die Uhr auf Tag (0 = Montag) und Uhrzeit.
func (f *bkFx) at(day, hour, min int) {
	f.env.setNow(f.mon.AddDate(0, 0, day).Add(time.Duration(hour)*time.Hour + time.Duration(min)*time.Minute))
}

func (f *bkFx) settings(t *testing.T, v map[string]any) {
	t.Helper()
	b, _ := json.Marshal(v)
	f.env.exec(t, `INSERT INTO site_settings (id, settings) VALUES (1, $1::jsonb)
		ON CONFLICT (id) DO UPDATE SET settings = EXCLUDED.settings`, string(b))
}

func (f *bkFx) book(t *testing.T, c *client, date string, weeks int) (int, map[string]any) {
	t.Helper()
	return f.env.do(t, c, "POST", "/api/member/book", map[string]any{"courseId": "co_t", "date": date, "weeks": weeks})
}

func (f *bkFx) count(t *testing.T, where string, args ...any) int {
	t.Helper()
	var n int
	if err := f.env.pool.QueryRow(context.Background(), `SELECT count(*) FROM bookings WHERE `+where, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func bkCreatedStatus(t *testing.T, b map[string]any, i int) string {
	t.Helper()
	cr, _ := b["created"].([]any)
	if len(cr) <= i {
		t.Fatalf("keine Buchung %d in %v", i, b)
	}
	return cr[i].(map[string]any)["status"].(string)
}

func bkNotifs(t *testing.T, f *bkFx, memberID, kind string) int {
	t.Helper()
	var n int
	if err := f.env.pool.QueryRow(context.Background(), `SELECT count(*) FROM notifications WHERE member_id = $1 AND kind = $2`, memberID, kind).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestBookingAuthz(t *testing.T) {
	f := newBkFx(t, 3)
	env := f.env
	if code, _ := f.book(t, nil, f.wed, 1); code != 401 {
		t.Fatalf("anonym buchen: %d", code)
	}
	for _, r := range [][2]string{
		{"POST", "/api/member/cancel"}, {"GET", "/api/member/appointments"}, {"POST", "/api/member/appointments"}, {"POST", "/api/member/appointments/respond"},
		{"GET", "/api/admin/bookings"}, {"POST", "/api/admin/bookings"}, {"POST", "/api/admin/bookings/x/attendance"},
		{"POST", "/api/admin/bookings/x/cancel"}, {"POST", "/api/admin/bookings/x/promote"}, {"POST", "/api/admin/slots/spots"},
		{"GET", "/api/admin/appointments"}, {"POST", "/api/admin/appointments"}, {"POST", "/api/admin/appointments/x"},
	} {
		if code, _ := env.do(t, nil, r[0], r[1], map[string]any{}); code != 401 {
			t.Errorf("anonym %s %s: %d", r[0], r[1], code)
		}
	}
	// Kunden-Sitzung ist keine Admin-Sitzung
	m := env.member(t, "m@example.de")
	if code, _ := env.do(t, m, "GET", "/api/admin/bookings", nil); code != 401 {
		t.Fatalf("kunde auf admin: %d", code)
	}
	// Trainer (ohne Zusatzrechte) darf Buchungen verwalten
	tr := env.admin(t, "trainer", roleTrainer)
	code, b := env.do(t, tr, "POST", "/api/admin/bookings", map[string]any{"courseId": "co_t", "date": f.wed, "memberId": m.id})
	if code != 201 || b["status"] != "booked" {
		t.Fatalf("trainer adminBook: %d %v", code, b)
	}
	if code, _ := env.do(t, tr, "GET", "/api/admin/bookings?from="+f.wed, nil); code != 200 {
		t.Fatalf("trainer week: %d", code)
	}
}

func TestBookingBasicsClosedAndWindow(t *testing.T) {
	f := newBkFx(t, 3)
	f.settings(t, map[string]any{
		"booking": map[string]any{"weeksAhead": 3, "maxSeries": 4},
		"hours":   map[string]any{"week": map[string]any{}, "exceptions": []any{map[string]any{"date": f.wed2, "closed": true}}},
	})
	a := f.env.member(t, "a@example.de")

	// Serie über 3 Wochen: Schließtag wird übersprungen
	code, b := f.book(t, a, f.wed, 3)
	if code != 200 {
		t.Fatalf("serie: %d %v", code, b)
	}
	if n := len(b["created"].([]any)); n != 2 {
		t.Fatalf("created: %v", b)
	}
	sk := b["skipped"].([]any)
	if len(sk) != 1 || sk[0].(map[string]any)["reason"] != "Studio geschlossen" || sk[0].(map[string]any)["date"] != f.wed2 {
		t.Fatalf("skipped: %v", b)
	}
	// nochmal: bereits gebucht
	_, b = f.book(t, a, f.wed, 1)
	sk = b["skipped"].([]any)
	if len(sk) != 1 || sk[0].(map[string]any)["reason"] != "bereits gebucht" {
		t.Fatalf("doppelt: %v", b)
	}
	if n := f.count(t, "member_id = $1 AND status <> 'cancelled'", a.id); n != 2 {
		t.Fatalf("anzahl: %d", n)
	}
	// Serie zu lang, Wochentag falsch, Vergangenheit, Fenster, unbekannter Kurs
	if code, _ := f.book(t, a, f.wed, 5); code != 400 {
		t.Fatalf("serie 5: %d", code)
	}
	if code, _ := f.book(t, a, f.wed, 0); code != 400 {
		t.Fatalf("serie 0: %d", code)
	}
	if code, _ := f.book(t, a, f.mon.Format(time.DateOnly), 1); code != 400 {
		t.Fatalf("wochentag: %d", code)
	}
	if code, _ := f.book(t, a, f.mon.AddDate(0, 0, -5).Format(time.DateOnly), 1); code != 400 {
		t.Fatalf("vergangenheit: %d", code)
	}
	far := f.mon.AddDate(0, 0, 7*5+2).Format(time.DateOnly)
	if code, b := f.book(t, a, far, 1); code != 400 {
		t.Fatalf("fenster: %d %v", code, b)
	}
	if code, _ := f.env.do(t, a, "POST", "/api/member/book", map[string]any{"courseId": "nix", "date": f.wed, "weeks": 1}); code != 404 {
		t.Fatalf("kurs unbekannt: %d", code)
	}
	if code, _ := f.env.do(t, a, "POST", "/api/member/book", map[string]any{"courseId": "co_t", "date": "kein-datum", "weeks": 1}); code != 400 {
		t.Fatalf("datum: %d", code)
	}
	// Slots: Schließtag nicht buchbar, Fenster
	_, s := f.env.do(t, a, "GET", "/api/slots?from="+f.wed+"&days=40", nil)
	slots := s["slots"].([]any)
	byDate := map[string]map[string]any{}
	for _, x := range slots {
		m := x.(map[string]any)
		byDate[m["date"].(string)] = m
	}
	if byDate[f.wed]["mine"] != "booked" || byDate[f.wed]["bookable"] != true {
		t.Fatalf("slot 1: %v", byDate[f.wed])
	}
	if byDate[f.wed2]["closed"] != true || byDate[f.wed2]["bookable"] != false {
		t.Fatalf("slot geschlossen: %v", byDate[f.wed2])
	}
	if byDate[far]["bookable"] != false {
		t.Fatalf("slot außerhalb Fenster: %v", byDate[far])
	}
}

func TestBookingRestrictedB7(t *testing.T) {
	f := newBkFx(t, 3)
	f.env.exec(t, `UPDATE courses SET allowed_tariffs = '{premium}', allowed_groups = '{team}' WHERE id = 'co_t'`)
	a := f.env.member(t, "a@example.de")
	if code, b := f.book(t, a, f.wed, 1); code != 403 {
		t.Fatalf("tarif: %d %v", code, b)
	}
	_, s := f.env.do(t, a, "GET", "/api/slots?from="+f.wed+"&days=1", nil)
	sl := s["slots"].([]any)[0].(map[string]any)
	if sl["allowed"] != false || sl["bookable"] != false || sl["restricted"] != true {
		t.Fatalf("slot: %v", sl)
	}
	// anonym: nicht erlaubt, aber Liste öffentlich
	_, s = f.env.do(t, nil, "GET", "/api/slots?from="+f.wed+"&days=1", nil)
	sl = s["slots"].([]any)[0].(map[string]any)
	if sl["allowed"] != false || sl["mine"] != nil {
		t.Fatalf("anonym: %v", sl)
	}
	// Gruppe
	f.env.exec(t, `UPDATE members SET groups = '{team}' WHERE id = $1`, a.id)
	if code, b := f.book(t, a, f.wed, 1); code != 200 || bkCreatedStatus(t, b, 0) != "booked" {
		t.Fatalf("gruppe: %d %v", code, b)
	}
	// Tarif
	c := f.env.member(t, "c@example.de")
	f.env.exec(t, `UPDATE members SET tariff = 'premium' WHERE id = $1`, c.id)
	if code, _ := f.book(t, c, f.wed, 1); code != 200 {
		t.Fatalf("tarif ok: %d", code)
	}
	// Mitglieds-ID
	d := f.env.member(t, "d@example.de")
	f.env.exec(t, `UPDATE courses SET allowed_member_ids = ARRAY[$1]`, d.id)
	if code, _ := f.book(t, d, f.wed, 1); code != 200 {
		t.Fatalf("id ok: %d", code)
	}
}

func TestMemberCancelOwnership(t *testing.T) {
	f := newBkFx(t, 3)
	a, b := f.env.member(t, "a@example.de"), f.env.member(t, "b@example.de")
	_, res := f.book(t, b, f.wed, 1)
	id := res["created"].([]any)[0].(map[string]any)["id"].(string)
	if code, _ := f.env.do(t, a, "POST", "/api/member/cancel", map[string]any{"id": id}); code != 404 {
		t.Fatalf("fremde Buchung: %d", code)
	}
	if code, _ := f.env.do(t, nil, "POST", "/api/member/cancel", map[string]any{"id": id}); code != 401 {
		t.Fatalf("anonym: %d", code)
	}
	if f.count(t, "id = $1 AND status = 'booked'", id) != 1 {
		t.Fatal("Buchung von B wurde verändert")
	}
	if code, _ := f.env.do(t, b, "POST", "/api/member/cancel", map[string]any{"id": id}); code != 200 {
		t.Fatalf("eigene: %d", code)
	}
	if code, _ := f.env.do(t, b, "POST", "/api/member/cancel", map[string]any{"id": id}); code != 404 {
		t.Fatalf("zweites Mal: %d", code)
	}
}

func TestMemberCancelDeadlineAndLate(t *testing.T) {
	cases := []struct {
		name     string
		day      int
		h, m     int
		settings map[string]any
		wantCode int
		wantLate bool
	}{
		{"fristgerecht (7h vorher, Standard 6h)", 2, 11, 0, nil, 200, false},
		{"genau an der Frist", 2, 12, 0, nil, 200, false},
		{"späte Absage (5h vorher)", 2, 13, 0, nil, 200, true},
		{"nach Kursbeginn", 2, 18, 30, nil, 400, false},
		{"eigene Frist 12h: 10h vorher ist spät", 2, 8, 0, map[string]any{"booking": map[string]any{"cancelHours": 12}}, 200, true},
		{"eigene Frist 2h: 5h vorher fristgerecht", 2, 13, 0, map[string]any{"booking": map[string]any{"cancelHours": 2}}, 200, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newBkFx(t, 1)
			if tc.settings != nil {
				f.settings(t, tc.settings)
			}
			a, w := f.env.member(t, "a@example.de"), f.env.member(t, "w@example.de")
			_, res := f.book(t, a, f.wed, 1)
			id := res["created"].([]any)[0].(map[string]any)["id"].(string)
			f.book(t, w, f.wed, 1) // Warteliste
			f.at(tc.day, tc.h, tc.m)
			code, b := f.env.do(t, a, "POST", "/api/member/cancel", map[string]any{"id": id})
			if code != tc.wantCode {
				t.Fatalf("code %d %v", code, b)
			}
			if code != 200 {
				if f.count(t, "id = $1 AND status = 'booked'", id) != 1 {
					t.Fatal("Buchung darf nicht storniert sein")
				}
				return
			}
			if b["cancelled"] != float64(1) {
				t.Fatalf("antwort: %v", b)
			}
			if f.count(t, "id = $1 AND status = 'cancelled' AND late_cancel = $2 AND cancelled_at IS NOT NULL", id, tc.wantLate) != 1 {
				t.Fatalf("late_cancel soll %v sein", tc.wantLate)
			}
			// Platz ist frei, Wartende wird (Standard) benachrichtigt statt nachzurücken
			if bkNotifs(t, f, w.id, "waitlist_spot_free") != 1 {
				t.Fatal("Warteliste nicht benachrichtigt")
			}
		})
	}
}

func TestMemberCancelSeriesSkipsLate(t *testing.T) {
	f := newBkFx(t, 3)
	a := f.env.member(t, "a@example.de")
	_, res := f.book(t, a, f.wed, 3)
	id := res["created"].([]any)[0].(map[string]any)["id"].(string)
	// Erster Termin ist spät (3h vorher), zwei weitere fristgerecht
	f.at(2, 15, 0)
	code, b := f.env.do(t, a, "POST", "/api/member/cancel", map[string]any{"id": id, "series": true})
	if code != 200 || b["cancelled"] != float64(2) {
		t.Fatalf("serie: %d %v", code, b)
	}
	if f.count(t, "member_id = $1 AND status = 'booked'", a.id) != 1 || f.count(t, "late_cancel") != 0 {
		t.Fatal("Serien-Absage darf keine späte Absage auslösen")
	}
	// Nur noch der späte Termin: Serien-Absage → Fehler, Einzelabsage → spät
	if code, _ := f.env.do(t, a, "POST", "/api/member/cancel", map[string]any{"id": id, "series": true}); code != 404 && code != 400 {
		t.Fatalf("nochmal: %d", code)
	}
	if code, _ := f.env.do(t, a, "POST", "/api/member/cancel", map[string]any{"id": id}); code != 200 {
		t.Fatalf("einzeln spät: %d", code)
	}
	if f.count(t, "late_cancel = true") != 1 {
		t.Fatal("späte Absage fehlt")
	}
}

func TestWaitlistAutoPromote(t *testing.T) {
	f := newBkFx(t, 1)
	f.settings(t, map[string]any{"booking": map[string]any{"waitlistAutoPromote": true}})
	a, b, c := f.env.member(t, "a@example.de"), f.env.member(t, "b@example.de"), f.env.member(t, "c@example.de")
	_, ra := f.book(t, a, f.wed, 1)
	if _, rb := f.book(t, b, f.wed, 1); bkCreatedStatus(t, rb, 0) != "waitlist" {
		t.Fatal("b soll auf die Warteliste")
	}
	f.book(t, c, f.wed, 1)
	if code, _ := f.env.do(t, a, "POST", "/api/member/cancel", map[string]any{"id": ra["created"].([]any)[0].(map[string]any)["id"]}); code != 200 {
		t.Fatal("cancel")
	}
	if f.count(t, "member_id = $1 AND status = 'booked'", b.id) != 1 || f.count(t, "member_id = $1 AND status = 'waitlist'", c.id) != 1 {
		t.Fatal("b soll nachrücken, c bleibt wartend")
	}
	if bkNotifs(t, f, b.id, "booking_promoted") != 1 || bkNotifs(t, f, c.id, "waitlist_spot_free") != 0 {
		t.Fatal("Benachrichtigungen")
	}
}

func TestWaitlistConfirmMode(t *testing.T) {
	f := newBkFx(t, 1)
	a, b, c, d := f.env.member(t, "a@example.de"), f.env.member(t, "b@example.de"), f.env.member(t, "c@example.de"), f.env.member(t, "d@example.de")
	_, ra := f.book(t, a, f.wed, 1)
	f.book(t, b, f.wed, 1)
	f.book(t, c, f.wed, 1)
	// Bestätigen ohne freien Platz: bleibt Warteliste
	if _, r := f.book(t, b, f.wed, 1); r["skipped"].([]any)[0].(map[string]any)["reason"] != "bereits auf der Warteliste" {
		t.Fatalf("b ohne Platz: %v", r)
	}
	f.env.do(t, a, "POST", "/api/member/cancel", map[string]any{"id": ra["created"].([]any)[0].(map[string]any)["id"]})
	if f.count(t, "status = 'booked'") != 0 {
		t.Fatal("nichts darf automatisch nachrücken")
	}
	if bkNotifs(t, f, b.id, "waitlist_spot_free") != 1 || bkNotifs(t, f, c.id, "waitlist_spot_free") != 1 || bkNotifs(t, f, b.id, "booking_promoted") != 0 {
		t.Fatal("alle Wartenden sollen benachrichtigt werden")
	}
	// c bestätigt zuerst: sein Eintrag wird gebucht (kein zweiter Eintrag)
	code, r := f.book(t, c, f.wed, 1)
	if code != 200 || bkCreatedStatus(t, r, 0) != "booked" || f.count(t, "member_id = $1", c.id) != 1 {
		t.Fatalf("c bestätigt: %d %v", code, r)
	}
	// b kommt zu spät
	if _, r := f.book(t, b, f.wed, 1); r["skipped"].([]any)[0].(map[string]any)["reason"] != "bereits auf der Warteliste" {
		t.Fatalf("b zu spät: %v", r)
	}
	// d ohne Wartelisten-Eintrag: Platz ist voll → Warteliste
	if _, r := f.book(t, d, f.wed, 1); bkCreatedStatus(t, r, 0) != "waitlist" {
		t.Fatal("d")
	}
}

func TestWaitlistNewcomerTakesFreedSeat(t *testing.T) {
	f := newBkFx(t, 1)
	a, b, d := f.env.member(t, "a@example.de"), f.env.member(t, "b@example.de"), f.env.member(t, "d@example.de")
	_, ra := f.book(t, a, f.wed, 1)
	f.book(t, b, f.wed, 1)
	f.env.do(t, a, "POST", "/api/member/cancel", map[string]any{"id": ra["created"].([]any)[0].(map[string]any)["id"]})
	// einfachste Regel: Neukunde bekommt den freien Platz, obwohl b wartet
	if _, r := f.book(t, d, f.wed, 1); bkCreatedStatus(t, r, 0) != "booked" {
		t.Fatalf("d: %v", r)
	}
}

func TestBookingConcurrency(t *testing.T) {
	f := newBkFx(t, 3)
	const n = 20
	members := make([]*client, n)
	for i := range members {
		members[i] = f.env.member(t, fmt.Sprintf("m%d@example.de", i))
	}
	var wg sync.WaitGroup
	codes := make([]int, n)
	start := make(chan struct{})
	for i := range members {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			codes[i], _ = f.book(t, members[i], f.wed, 1)
		}()
	}
	close(start)
	wg.Wait()
	for i, c := range codes {
		if c != 200 {
			t.Errorf("anfrage %d: %d", i, c)
		}
	}
	if b, w := f.count(t, "status = 'booked'"), f.count(t, "status = 'waitlist'"); b != 3 || w != n-3 {
		t.Fatalf("booked=%d waitlist=%d", b, w)
	}
	// Gleichzeitiges Doppelt-Buchen derselben Person → genau eine aktive Buchung
	var wg2 sync.WaitGroup
	m := members[0]
	for i := 0; i < 8; i++ {
		wg2.Add(1)
		go func() {
			defer wg2.Done()
			if code, _ := f.book(t, m, f.wed2, 1); code != 200 {
				t.Errorf("doppelt: %d", code)
			}
		}()
	}
	wg2.Wait()
	if f.count(t, "member_id = $1 AND date = $2::date AND status <> 'cancelled'", m.id, f.wed2) != 1 {
		t.Fatal("mehr als eine aktive Buchung")
	}
}

func TestAdminBookingFlow(t *testing.T) {
	f := newBkFx(t, 1)
	f.settings(t, map[string]any{"booking": map[string]any{"waitlistAutoPromote": true}})
	env := f.env
	adm := env.admin(t, "chef", roleOwner)
	a, b := env.member(t, "a@example.de"), env.member(t, "b@example.de")

	code, r1 := env.do(t, adm, "POST", "/api/admin/bookings", map[string]any{"courseId": "co_t", "date": f.wed, "memberId": a.id})
	if code != 201 || r1["status"] != "booked" {
		t.Fatalf("a: %d %v", code, r1)
	}
	if code, _ := env.do(t, adm, "POST", "/api/admin/bookings", map[string]any{"courseId": "co_t", "date": f.wed, "memberId": a.id}); code != 409 {
		t.Fatalf("doppelt: %d", code)
	}
	if code, _ := env.do(t, adm, "POST", "/api/admin/bookings", map[string]any{"courseId": "co_t", "date": f.wed, "memberId": "nix"}); code != 404 {
		t.Fatalf("unbekannter Kunde: %d", code)
	}
	_, r2 := env.do(t, adm, "POST", "/api/admin/bookings", map[string]any{"courseId": "co_t", "date": f.wed, "memberId": b.id})
	if r2["status"] != "waitlist" {
		t.Fatalf("b: %v", r2)
	}
	// Woche: Teilnehmer und Warteliste
	code, wk := env.do(t, adm, "GET", "/api/admin/bookings?from="+f.wed, nil)
	if code != 200 || wk["from"] != f.mon.Format(time.DateOnly) {
		t.Fatalf("woche: %d %v", code, wk)
	}
	slot := wk["slots"].([]any)[0].(map[string]any)
	if len(slot["participants"].([]any)) != 1 || len(slot["waitlist"].([]any)) != 1 || slot["spots"] != float64(1) || slot["overridden"] != false {
		t.Fatalf("slot: %v", slot)
	}
	// Anwesenheit
	for val, want := range map[string]any{"attended": true, "noshow": false, "open": nil} {
		code, r := env.do(t, adm, "POST", "/api/admin/bookings/"+r1["id"].(string)+"/attendance", map[string]any{"value": val})
		if code != 200 || r["attendance"] != val {
			t.Fatalf("attendance %s: %d %v", val, code, r)
		}
		var got *bool
		_ = env.pool.QueryRow(context.Background(), `SELECT attended FROM bookings WHERE id = $1`, r1["id"]).Scan(&got)
		if (want == nil) != (got == nil) || (got != nil && *got != want) {
			t.Fatalf("attended %s: %v", val, got)
		}
	}
	if code, _ := env.do(t, adm, "POST", "/api/admin/bookings/"+r1["id"].(string)+"/attendance", map[string]any{"value": "komisch"}); code != 400 {
		t.Fatalf("ungültiger Wert: %d", code)
	}
	if code, _ := env.do(t, adm, "POST", "/api/admin/bookings/"+r2["id"].(string)+"/attendance", map[string]any{"value": "attended"}); code != 404 {
		t.Fatalf("Warteliste Anwesenheit: %d", code)
	}
	// Plätze erhöhen: Wartende rückt automatisch nach
	if code, _ := env.do(t, adm, "POST", "/api/admin/slots/spots", map[string]any{"courseId": "co_t", "date": f.wed, "spots": 2}); code != 200 {
		t.Fatal("spots")
	}
	if f.count(t, "id = $1 AND status = 'booked'", r2["id"]) != 1 || bkNotifs(t, f, b.id, "booking_promoted") != 1 {
		t.Fatal("b soll nachgerückt sein")
	}
	_, wk = env.do(t, adm, "GET", "/api/admin/bookings?from="+f.wed, nil)
	if s := wk["slots"].([]any)[0].(map[string]any); s["spots"] != float64(2) || s["baseSpots"] != float64(1) || s["overridden"] != true {
		t.Fatalf("override: %v", s)
	}
	// Zurück auf Standard, ungültige Werte
	if code, _ := env.do(t, adm, "POST", "/api/admin/slots/spots", map[string]any{"courseId": "co_t", "date": f.wed, "spots": nil}); code != 200 {
		t.Fatal("reset")
	}
	for _, bad := range []any{-1, 101} {
		if code, _ := env.do(t, adm, "POST", "/api/admin/slots/spots", map[string]any{"courseId": "co_t", "date": f.wed, "spots": bad}); code != 400 {
			t.Fatalf("spots %v: %d", bad, code)
		}
	}
	if code, _ := env.do(t, adm, "POST", "/api/admin/slots/spots", map[string]any{"courseId": "co_t", "date": f.mon.Format(time.DateOnly), "spots": 2}); code != 400 {
		t.Fatal("falscher Wochentag")
	}
	// Admin-Storno (auch ohne Frist): kein late_cancel, Benachrichtigung
	f.at(2, 17, 0)
	if code, _ := env.do(t, adm, "POST", "/api/admin/bookings/"+r1["id"].(string)+"/cancel", map[string]any{}); code != 200 {
		t.Fatal("admin cancel")
	}
	if f.count(t, "id = $1 AND status = 'cancelled' AND late_cancel = false", r1["id"]) != 1 || bkNotifs(t, f, a.id, "booking_cancelled") != 1 {
		t.Fatal("admin cancel Zustand")
	}
	if code, _ := env.do(t, adm, "POST", "/api/admin/bookings/"+r1["id"].(string)+"/cancel", map[string]any{}); code != 404 {
		t.Fatal("zweimal")
	}
}

func TestAdminPromoteAndForce(t *testing.T) {
	f := newBkFx(t, 1)
	env := f.env
	adm := env.admin(t, "chef", roleOwner)
	a, b, c := env.member(t, "a@example.de"), env.member(t, "b@example.de"), env.member(t, "c@example.de")
	env.do(t, adm, "POST", "/api/admin/bookings", map[string]any{"courseId": "co_t", "date": f.wed, "memberId": a.id})
	_, rb := env.do(t, adm, "POST", "/api/admin/bookings", map[string]any{"courseId": "co_t", "date": f.wed, "memberId": b.id})
	_, rc := env.do(t, adm, "POST", "/api/admin/bookings", map[string]any{"courseId": "co_t", "date": f.wed, "memberId": c.id, "force": true})
	if rb["status"] != "waitlist" || rc["status"] != "booked" {
		t.Fatalf("%v %v", rb, rc)
	}
	if code, _ := env.do(t, adm, "POST", "/api/admin/bookings/"+rc["id"].(string)+"/promote", map[string]any{}); code != 404 {
		t.Fatalf("promote auf gebuchte: %d", code)
	}
	if code, _ := env.do(t, adm, "POST", "/api/admin/bookings/"+rb["id"].(string)+"/promote", map[string]any{}); code != 200 {
		t.Fatal("promote")
	}
	if f.count(t, "status = 'booked'") != 3 || bkNotifs(t, f, b.id, "booking_promoted") != 1 {
		t.Fatal("promote Zustand")
	}
}

func TestSlotsAnonymousHasNoPersonalData(t *testing.T) {
	f := newBkFx(t, 3)
	a := f.env.member(t, "a@example.de")
	f.book(t, a, f.wed, 1)
	code, raw := f.env.doRaw(t, nil, "GET", "/api/slots?from="+f.wed+"&days=1", nil, nil)
	if code != 200 {
		t.Fatalf("code %d", code)
	}
	var s struct {
		Slots []map[string]any `json:"slots"`
	}
	_ = json.Unmarshal(raw, &s)
	if len(s.Slots) != 1 || s.Slots[0]["booked"] != float64(1) || s.Slots[0]["mine"] != nil {
		t.Fatalf("slots: %s", raw)
	}
	for _, k := range []string{"name", "email", "memberId"} {
		if _, ok := s.Slots[0][k]; ok {
			t.Fatalf("Feld %s darf nicht öffentlich sein", k)
		}
	}
}
