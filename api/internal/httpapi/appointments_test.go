package httpapi

import (
	"bytes"
	"context"
	"testing"
	"time"
)

func apptSlotBody(f *bkFx, daysAhead, hour int) map[string]any {
	d := f.mon.AddDate(0, 0, daysAhead)
	return map[string]any{"date": d.Format(time.DateOnly), "start": time.Date(2000, 1, 1, hour, 0, 0, 0, time.UTC).Format("15:04")}
}

func TestAppointmentFlowCounterAcceptAndAdminNote(t *testing.T) {
	f := newBkFx(t, 3)
	env := f.env
	adm := env.admin(t, "chef", roleOwner)
	m, other := env.member(t, "m@example.de"), env.member(t, "o@example.de")

	code, r := env.do(t, m, "POST", "/api/member/appointments", map[string]any{
		"type": "pt", "preferred": apptSlotBody(f, 3, 17), "alternative": apptSlotBody(f, 4, 10), "note": "Schulter"})
	if code != 201 {
		t.Fatalf("anfrage: %d %v", code, r)
	}
	ap := r["appointment"].(map[string]any)
	id := ap["id"].(string)
	if ap["status"] != "requested" || ap["memberId"] != m.id || ap["name"] != "Kunde m@example.de" {
		t.Fatalf("anfrage: %v", ap)
	}
	// Admin: Gegenvorschlag mit interner Notiz
	code, r = env.do(t, adm, "POST", "/api/admin/appointments/"+id, map[string]any{
		"action": "counter", "slot": apptSlotBody(f, 3, 18), "note": "18 Uhr?", "adminNote": "Kunde ist oft spät"})
	if code != 200 || r["appointment"].(map[string]any)["status"] != "counter" || r["appointment"].(map[string]any)["adminNote"] != "Kunde ist oft spät" {
		t.Fatalf("counter: %d %v", code, r)
	}
	if bkNotifs(t, f, m.id, "appointment_counter") != 1 {
		t.Fatal("Benachrichtigung counter")
	}
	// adminNote nie in Kundenantworten
	for _, path := range []string{"/api/member/appointments", "/api/member/me"} {
		_, raw := env.doRaw(t, m, "GET", path, nil, nil)
		if bytes.Contains(raw, []byte("adminNote")) || bytes.Contains(raw, []byte("Kunde ist oft")) {
			t.Fatalf("adminNote in %s: %s", path, raw)
		}
	}
	_, list := env.do(t, m, "GET", "/api/member/appointments", nil)
	if len(list["appointments"].([]any)) != 1 || list["appointments"].([]any)[0].(map[string]any)["proposal"].(map[string]any)["start"] != "18:00" {
		t.Fatalf("liste: %v", list)
	}
	// Admin-Liste enthält die Notiz
	_, al := env.do(t, adm, "GET", "/api/admin/appointments", nil)
	if al["appointments"].([]any)[0].(map[string]any)["adminNote"] != "Kunde ist oft spät" {
		t.Fatalf("admin liste: %v", al)
	}
	// Fremder Kunde: 404, Zustand unverändert
	if code, _ := env.do(t, other, "POST", "/api/member/appointments/respond", map[string]any{"id": id, "action": "accept"}); code != 404 {
		t.Fatalf("fremd: %d", code)
	}
	// Kunde nimmt an
	code, r = env.do(t, m, "POST", "/api/member/appointments/respond", map[string]any{"id": id, "action": "accept"})
	got := r["appointment"].(map[string]any)
	if code != 200 || got["status"] != "confirmed" || got["confirmed"].(map[string]any)["start"] != "18:00" || got["adminNote"] != nil {
		t.Fatalf("accept: %d %v", code, r)
	}
	// nochmal: nicht mehr möglich
	if code, _ := env.do(t, m, "POST", "/api/member/appointments/respond", map[string]any{"id": id, "action": "accept"}); code != 409 {
		t.Fatalf("zweites Mal: %d", code)
	}
	if code, _ := env.do(t, adm, "POST", "/api/admin/appointments/"+id, map[string]any{"action": "decline"}); code != 409 {
		t.Fatalf("admin nach Antwort: %d", code)
	}
}

func TestAppointmentCounterDeclineAndConfirmDecline(t *testing.T) {
	f := newBkFx(t, 3)
	env := f.env
	adm := env.admin(t, "chef", roleOwner)
	tr := env.admin(t, "trainer", roleTrainer)
	m := env.member(t, "m@example.de")

	_, r := env.do(t, m, "POST", "/api/member/appointments", map[string]any{"type": "checkup", "preferred": apptSlotBody(f, 3, 9)})
	id := r["appointment"].(map[string]any)["id"].(string)
	env.do(t, tr, "POST", "/api/admin/appointments/"+id, map[string]any{"action": "counter", "slot": apptSlotBody(f, 4, 9)})
	code, r := env.do(t, m, "POST", "/api/member/appointments/respond", map[string]any{"id": id, "action": "decline"})
	got := r["appointment"].(map[string]any)
	if code != 200 || got["status"] != "declined" || got["declinedBy"] != "member" || got["proposal"] != nil {
		t.Fatalf("decline: %d %v", code, r)
	}

	// Admin bestätigt Anfrage mit abweichendem Termin; Admin lehnt andere ab
	_, r = env.do(t, m, "POST", "/api/member/appointments", map[string]any{"type": "pt", "preferred": apptSlotBody(f, 3, 9)})
	id2 := r["appointment"].(map[string]any)["id"].(string)
	code, r = env.do(t, adm, "POST", "/api/admin/appointments/"+id2, map[string]any{"action": "confirm", "slot": apptSlotBody(f, 5, 11)})
	if code != 200 || r["appointment"].(map[string]any)["confirmed"].(map[string]any)["start"] != "11:00" || bkNotifs(t, f, m.id, "appointment_confirmed") != 1 {
		t.Fatalf("confirm: %d %v", code, r)
	}
	_, r = env.do(t, m, "POST", "/api/member/appointments", map[string]any{"type": "pt", "preferred": apptSlotBody(f, 3, 9)})
	id3 := r["appointment"].(map[string]any)["id"].(string)
	code, r = env.do(t, adm, "POST", "/api/admin/appointments/"+id3, map[string]any{"action": "decline"})
	if code != 200 || r["appointment"].(map[string]any)["declinedBy"] != "admin" || bkNotifs(t, f, m.id, "appointment_declined") != 1 {
		t.Fatalf("admin decline: %d %v", code, r)
	}
	// Ungültig
	if code, _ := env.do(t, adm, "POST", "/api/admin/appointments/"+id3, map[string]any{"action": "boom"}); code != 400 {
		t.Fatalf("aktion: %d", code)
	}
	if code, _ := env.do(t, adm, "POST", "/api/admin/appointments/nix", map[string]any{"action": "decline"}); code != 404 {
		t.Fatalf("unbekannt: %d", code)
	}
	if code, _ := env.do(t, adm, "POST", "/api/admin/appointments/"+id3, map[string]any{"action": "counter"}); code != 400 {
		t.Fatalf("counter ohne slot: %d", code)
	}
}

func TestAppointmentRequestValidation(t *testing.T) {
	f := newBkFx(t, 3)
	f.settings(t, map[string]any{
		"appointments": map[string]any{"minLeadHours": 24, "daysAhead": 30, "types": map[string]any{}},
		"hours":        map[string]any{"week": map[string]any{}, "exceptions": []any{map[string]any{"date": f.mon.AddDate(0, 0, 6).Format(time.DateOnly), "closed": true}}},
	})
	env := f.env
	m := env.member(t, "m@example.de")
	post := func(body map[string]any) int {
		code, _ := env.do(t, m, "POST", "/api/member/appointments", body)
		return code
	}
	good := apptSlotBody(f, 3, 17)
	if c := post(map[string]any{"type": "pt", "preferred": good}); c != 201 {
		t.Fatalf("gut: %d", c)
	}
	bad := map[string]map[string]any{
		"art":         {"type": "massage", "preferred": good},
		"zu kurzfr.":  {"type": "pt", "preferred": map[string]any{"date": f.mon.Format(time.DateOnly), "start": "17:00"}},
		"zu weit":     {"type": "pt", "preferred": apptSlotBody(f, 40, 17)},
		"geschlossen": {"type": "pt", "preferred": apptSlotBody(f, 6, 17)},
		"zu früh":     {"type": "pt", "preferred": apptSlotBody(f, 3, 5)},
		"zu spät":     {"type": "pt", "preferred": map[string]any{"date": good["date"], "start": "21:30"}},
		"uhrzeit":     {"type": "pt", "preferred": map[string]any{"date": good["date"], "start": "25:00"}},
		"alternative": {"type": "pt", "preferred": good, "alternative": apptSlotBody(f, 40, 10)},
	}
	for name, body := range bad {
		if c := post(body); c != 400 {
			t.Errorf("%s: %d", name, c)
		}
	}
	// höchstens 5 offene
	for i := 0; i < 4; i++ {
		if c := post(map[string]any{"type": "pt", "preferred": good}); c != 201 {
			t.Fatalf("offen %d: %d", i, c)
		}
	}
	if c := post(map[string]any{"type": "pt", "preferred": good}); c != 429 {
		t.Fatalf("sechste: %d", c)
	}
}

func TestAppointmentAdminCreateAndMemberPTCancel(t *testing.T) {
	f := newBkFx(t, 3)
	env := f.env
	adm := env.admin(t, "chef", roleOwner)
	m := env.member(t, "m@example.de")

	// Admin legt PT in 3 Tagen und Check-up in 3 Tagen an
	_, r := env.do(t, adm, "POST", "/api/admin/appointments", map[string]any{"memberId": m.id, "type": "pt", "slot": apptSlotBody(f, 3, 17), "note": "x"})
	pt := r["appointment"].(map[string]any)["id"].(string)
	if r["appointment"].(map[string]any)["status"] != "confirmed" {
		t.Fatalf("create: %v", r)
	}
	_, r = env.do(t, adm, "POST", "/api/admin/appointments", map[string]any{"memberId": m.id, "type": "checkup", "slot": apptSlotBody(f, 3, 17)})
	cu := r["appointment"].(map[string]any)["id"].(string)
	if code, _ := env.do(t, adm, "POST", "/api/admin/appointments", map[string]any{"memberId": "nix", "type": "pt", "slot": apptSlotBody(f, 3, 17)}); code != 404 {
		t.Fatal("unbekannter Kunde")
	}
	// Annehmen eines bestätigten Termins ist nicht sinnvoll
	if code, _ := env.do(t, m, "POST", "/api/member/appointments/respond", map[string]any{"id": pt, "action": "accept"}); code != 409 {
		t.Fatal("accept confirmed")
	}
	// Check-up: wie Mock keine Kundenabsage
	if code, _ := env.do(t, m, "POST", "/api/member/appointments/respond", map[string]any{"id": cu, "action": "decline"}); code != 409 {
		t.Fatal("check-up absage")
	}
	// PT weniger als 24h vorher: abgelehnt; mehr als 24h: ok
	f.at(3, 10, 0) // 7h vor 17:00
	if code, _ := env.do(t, m, "POST", "/api/member/appointments/respond", map[string]any{"id": pt, "action": "decline"}); code != 409 {
		t.Fatal("PT < 24h")
	}
	f.at(2, 16, 0) // 25h vorher
	code, r := env.do(t, m, "POST", "/api/member/appointments/respond", map[string]any{"id": pt, "action": "decline"})
	got, _ := r["appointment"].(map[string]any)
	if code != 200 || got["status"] != "declined" || got["declinedBy"] != "member" || got["confirmed"] != nil {
		t.Fatalf("PT >= 24h: %d %v", code, r)
	}
	var n int
	_ = env.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'appointment.respond'`).Scan(&n)
	if n != 1 {
		t.Fatalf("audit: %d", n)
	}
}
