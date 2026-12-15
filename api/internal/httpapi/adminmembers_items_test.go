package httpapi

import (
	"strings"
	"testing"
)

func testPlanBody() map[string]any {
	return map[string]any{
		"title": "Plan A", "start": "2026-11-01", "goal": "Kraft",
		"days": []any{map[string]any{"name": "Einheit 1", "exercises": []any{
			map[string]any{"id": "e1", "group": "A1", "name": "Kniebeuge", "sets": 4, "reps": "6-8", "tempo": "3010", "rest": 90},
			map[string]any{"id": "e2", "group": "A2", "name": "Plank", "sets": 3, "reps": "30s", "tempo": "", "rest": 60},
		}}},
	}
}

func TestAdminMemberItemsLifecycle(t *testing.T) {
	env := memberEnv(t)
	adm := env.admin(t, "trainer", roleTrainer)
	cust := env.member(t, "a@example.de")
	id := env.memberID(t, "a@example.de")
	base := "/api/admin/members/" + id

	// Plan anlegen
	code, b := env.do(t, adm, "POST", base+"/plans", testPlanBody())
	wantCode(t, "plan", code, 201, b)
	planID := b["id"].(string)
	_, d := env.do(t, adm, "GET", base, nil)
	dayID := mget(d, "plans", 0, "days", 0, "id").(string)
	if mget(d, "plans", 0, "title") != "Plan A" || !strings.HasPrefix(dayID, "d_") || mget(d, "plans", 0, "days", 0, "exercises", 0, "id") != "e1" {
		t.Fatalf("plan: %v", mget(d, "plans", 0))
	}

	// Log mit Sätzen (auch leerer Satz und Gewicht 0 bleiben erhalten)
	logBody := map[string]any{"planId": planID, "dayId": dayID, "date": "2026-12-01", "note": "gut", "sets": map[string]any{
		"e1": []any{map[string]any{"reps": 8, "kg": 60}, map[string]any{}, map[string]any{"reps": 6, "kg": 0}},
		"e2": []any{map[string]any{}},
		"zz": []any{map[string]any{"reps": 1}},
	}}
	code, b = env.do(t, adm, "POST", base+"/logs", logBody)
	wantCode(t, "log", code, 201, b)
	logID := b["id"].(string)
	_, me := env.do(t, cust, "GET", "/api/member/me", nil)
	lg := mget(me, "plans", 0, "logs", 0)
	if mget(lg, "id") != logID || mget(lg, "date") != "2026-12-01" || mlen(mget(lg, "sets", "e1")) != 3 || mget(lg, "sets", "e2") != nil ||
		mget(lg, "sets", "zz") != nil || mget(lg, "sets", "e1", 0, "kg") != 60.0 || mget(lg, "sets", "e1", 2, "kg") != 0.0 || mget(lg, "sets", "e1", 1, "reps") != nil {
		t.Fatalf("log: %v", lg)
	}
	// Log ändern: Sätze werden ersetzt
	logBody["id"] = logID
	logBody["sets"] = map[string]any{"e2": []any{map[string]any{"sec": 45.5}}}
	code, b = env.do(t, adm, "POST", base+"/logs", logBody)
	wantCode(t, "log ändern", code, 201, b)
	_, me = env.do(t, cust, "GET", "/api/member/me", nil)
	lg = mget(me, "plans", 0, "logs", 0)
	if mlen(mget(me, "plans", 0, "logs")) != 1 || mget(lg, "sets", "e1") != nil || mget(lg, "sets", "e2", 0, "sec") != 45.5 {
		t.Fatalf("log nach Änderung: %v", lg)
	}

	// Messung + Check-up
	code, b = env.do(t, adm, "POST", base+"/measurements", map[string]any{"date": "2026-12-02", "weight": 81.234, "bodyfat": 18, "skinfolds": map[string]any{"bauch": 20, "unbekannt": 5}, "girths": map[string]any{"huefte": 100}, "note": "n"})
	wantCode(t, "messung", code, 201, b)
	msID := b["id"].(string)
	code, b = env.do(t, adm, "POST", base+"/checkups", map[string]any{
		"date": "2026-12-03", "measurementId": msID, "planId": planID, "note": "INTERN-SECRET", "customerNote": "Für dich",
		"screen": map[string]any{"fuss1": map[string]any{"flag": true, "note": "PUNKTNOTIZ-X"}, "fuss2": map[string]any{"flag": false, "note": ""}, "bogus": map[string]any{"flag": true}},
	})
	wantCode(t, "checkup", code, 201, b)
	cuID := b["id"].(string)
	_, d = env.do(t, adm, "GET", base, nil)
	if mget(d, "measurements", 0, "weight") != 81.23 || mget(d, "measurements", 0, "skinfolds", "bauch") != 20.0 || mget(d, "measurements", 0, "skinfolds", "unbekannt") != nil {
		t.Fatalf("messung: %v", mget(d, "measurements", 0))
	}
	c := mget(d, "checkups", 0)
	if mget(c, "note") != "INTERN-SECRET" || mget(c, "customerNote") != "Für dich" || mget(c, "screen", "fuss1", "flag") != true ||
		mget(c, "screen", "bogus") != nil || mget(c, "screen", "fuss2") != nil || mget(c, "screen", "_customerNote") != nil || mget(c, "planId") != planID {
		t.Fatalf("checkup (admin): %v", c)
	}
	code, raw := env.doRaw(t, cust, "GET", "/api/member/me", nil, nil)
	wantCode(t, "me", code, 200, string(raw))
	if strings.Contains(string(raw), "INTERN-SECRET") || strings.Contains(string(raw), "PUNKTNOTIZ-X") || !strings.Contains(string(raw), "Für dich") {
		t.Fatalf("Kundensicht: %s", raw)
	}
	// Check-up ändern (Messung entfällt)
	code, b = env.do(t, adm, "POST", base+"/checkups", map[string]any{"id": cuID, "date": "2026-12-03", "note": "neu", "screen": map[string]any{}})
	wantCode(t, "checkup ändern", code, 201, b)
	_, d = env.do(t, adm, "GET", base, nil)
	if mlen(d["checkups"]) != 1 || mget(d, "checkups", 0, "measurementId") != nil || mget(d, "checkups", 0, "customerNote") != "" {
		t.Fatalf("checkup nach Änderung: %v", d["checkups"])
	}

	// Löschen: Log braucht ?plan=, falscher Plan → 404
	if code, _ := env.do(t, adm, "DELETE", base+"/logs/"+logID, nil); code != 404 {
		t.Fatalf("Log ohne plan: %d", code)
	}
	if code, _ := env.do(t, adm, "DELETE", base+"/logs/"+logID+"?plan=pl_x", nil); code != 404 {
		t.Fatalf("Log falscher plan: %d", code)
	}
	if code, b := env.do(t, adm, "DELETE", base+"/logs/"+logID+"?plan="+planID, nil); code != 200 {
		t.Fatalf("Log löschen: %d %v", code, b)
	}
	if env.count(t, `SELECT count(*) FROM log_sets`) != 0 {
		t.Fatal("Sätze übrig")
	}
	// Plan löschen: Check-up bleibt, Verknüpfung entfällt
	env.do(t, adm, "POST", base+"/checkups", map[string]any{"id": cuID, "date": "2026-12-03", "planId": planID, "measurementId": msID})
	if code, b := env.do(t, adm, "DELETE", base+"/plans/"+planID, nil); code != 200 {
		t.Fatalf("Plan löschen: %d %v", code, b)
	}
	if code, b := env.do(t, adm, "DELETE", base+"/measurements/"+msID, nil); code != 200 {
		t.Fatalf("Messung löschen: %d %v", code, b)
	}
	_, d = env.do(t, adm, "GET", base, nil)
	if mlen(d["plans"]) != 0 || mlen(d["measurements"]) != 0 || mlen(d["checkups"]) != 1 || mget(d, "checkups", 0, "planId") != nil || mget(d, "checkups", 0, "measurementId") != nil {
		t.Fatalf("nach Löschen: %v", d)
	}
	if code, _ := env.do(t, adm, "DELETE", base+"/checkups/"+cuID, nil); code != 200 {
		t.Fatal("Check-up löschen")
	}
	if code, _ := env.do(t, adm, "DELETE", base+"/checkups/"+cuID, nil); code != 404 {
		t.Fatal("zweites Löschen")
	}
	if code, _ := env.do(t, adm, "DELETE", base+"/dinge/x", nil); code != 404 {
		t.Fatal("unbekannte Ressource")
	}
}

func TestAdminMemberItemsValidationAndIsolation(t *testing.T) {
	env := memberEnv(t)
	adm := env.admin(t, "trainer", roleTrainer)
	env.member(t, "a@example.de")
	env.member(t, "b@example.de")
	a, b2 := env.memberID(t, "a@example.de"), env.memberID(t, "b@example.de")
	baseA, baseB := "/api/admin/members/"+a, "/api/admin/members/"+b2

	code, r := env.do(t, adm, "POST", baseB+"/plans", testPlanBody())
	wantCode(t, "plan B", code, 201, r)
	planB := r["id"].(string)
	code, r = env.do(t, adm, "POST", baseB+"/measurements", map[string]any{"date": "2026-12-02", "weight": 80})
	wantCode(t, "messung B", code, 201, r)
	msB := r["id"].(string)

	// fremde Objekte: Plan/Messung/Check-up eines anderen Kunden sind für A nicht erreichbar
	for _, c := range []struct {
		name, method, path string
		body               map[string]any
		want               int
	}{
		{"Plan ändern", "POST", baseA + "/plans", map[string]any{"id": planB, "title": "X", "start": "2026-11-01"}, 404},
		{"Log in fremden Plan", "POST", baseA + "/logs", map[string]any{"planId": planB, "dayId": "d", "date": "2026-12-01"}, 404},
		{"Messung ändern", "POST", baseA + "/measurements", map[string]any{"id": msB, "date": "2026-12-01"}, 404},
		{"Check-up mit fremder Messung", "POST", baseA + "/checkups", map[string]any{"date": "2026-12-01", "measurementId": msB}, 400},
		{"Check-up mit fremdem Plan", "POST", baseA + "/checkups", map[string]any{"date": "2026-12-01", "planId": planB}, 400},
		{"Plan löschen", "DELETE", baseA + "/plans/" + planB, nil, 404},
		{"Messung löschen", "DELETE", baseA + "/measurements/" + msB, nil, 404},
		{"unbekannter Kunde", "POST", "/api/admin/members/nope/plans", testPlanBody(), 404},
	} {
		if code, r := env.do(t, adm, c.method, c.path, c.body); code != c.want {
			t.Errorf("%s: erwartet %d, bekam %d %v", c.name, c.want, code, r)
		}
	}
	if env.count(t, `SELECT count(*) FROM plans WHERE member_id = $1`, b2) != 1 || env.count(t, `SELECT count(*) FROM measurements WHERE member_id = $1`, b2) != 1 {
		t.Fatal("Daten von B verändert")
	}

	plan := func(mod func(p map[string]any)) map[string]any {
		p := testPlanBody()
		mod(p)
		return p
	}
	exercise := func(p map[string]any) map[string]any {
		return p["days"].([]any)[0].(map[string]any)["exercises"].([]any)[0].(map[string]any)
	}
	tooMany := make([]any, 15)
	for i := range tooMany {
		tooMany[i] = map[string]any{"name": "E", "exercises": []any{}}
	}
	bad := []struct {
		name, path string
		body       map[string]any
		want       string
	}{
		{"Sätze zu viele", baseA + "/plans", plan(func(p map[string]any) { exercise(p)["sets"] = 21 }), "Sätze: bitte eine ganze Zahl von 0 bis 20 angeben."},
		{"Sätze negativ", baseA + "/plans", plan(func(p map[string]any) { exercise(p)["sets"] = -1 }), "Sätze: bitte eine ganze Zahl von 0 bis 20 angeben."},
		{"Sätze Dezimal", baseA + "/plans", plan(func(p map[string]any) { exercise(p)["sets"] = 2.5 }), "Sätze: bitte eine ganze Zahl von 0 bis 20 angeben."},
		{"Pause zu lang", baseA + "/plans", plan(func(p map[string]any) { exercise(p)["rest"] = 901 }), "Pause: bitte Sekunden von 0 bis 900 angeben."},
		{"zu viele Einheiten", baseA + "/plans", plan(func(p map[string]any) { p["days"] = tooMany }), "Ein Plan kann höchstens 14 Einheiten haben."},
		{"Titel fehlt", baseA + "/plans", plan(func(p map[string]any) { delete(p, "title") }), "Titel ist ein Pflichtfeld."},
		{"Start fehlt", baseA + "/plans", plan(func(p map[string]any) { delete(p, "start") }), "Start ist ein Pflichtfeld."},
		{"Ende vor Start", baseA + "/plans", plan(func(p map[string]any) { p["end"] = "2026-10-01" }), "Das Ende liegt vor dem Start."},
		{"doppelte IDs", baseA + "/plans", plan(func(p map[string]any) { exercise(p)["id"] = "e2" }), "Einheiten und Übungen brauchen eindeutige IDs."},
		{"Messung Gewicht", baseA + "/measurements", map[string]any{"date": "2026-12-01", "weight": 5}, "Gewicht: bitte einen Wert zwischen 20 und 400 angeben."},
		{"Messung Hautfalte negativ", baseA + "/measurements", map[string]any{"date": "2026-12-01", "skinfolds": map[string]any{"bauch": -3}}, "Hautfalte: bitte einen Wert zwischen 0 und 100 angeben."},
		{"Messung Datum", baseA + "/measurements", map[string]any{"weight": 80}, "Datum ist ein Pflichtfeld."},
		{"Messung Zahl als Text", baseA + "/measurements", map[string]any{"date": "2026-12-01", "weight": "80"}, "Gewicht: bitte einen Wert zwischen 20 und 400 angeben."},
	}
	for _, tt := range bad {
		if code, r := env.do(t, adm, "POST", tt.path, tt.body); code != 400 || r["error"] != tt.want {
			t.Errorf("%s: erwartet 400 %q, bekam %d %v", tt.name, tt.want, code, r)
		}
	}
	// Log-Prüfungen
	code, r = env.do(t, adm, "POST", baseA+"/plans", testPlanBody())
	wantCode(t, "plan A", code, 201, r)
	planA := r["id"].(string)
	_, d := env.do(t, adm, "GET", baseA, nil)
	dayID := mget(d, "plans", 0, "days", 0, "id").(string)
	logBad := []struct {
		name string
		body map[string]any
		want string
	}{
		{"Einheit unbekannt", map[string]any{"planId": planA, "dayId": "nope", "date": "2026-12-01"}, "Bitte wähle eine Einheit des Plans."},
		{"Datum fehlt", map[string]any{"planId": planA, "dayId": dayID}, "Datum ist ein Pflichtfeld."},
		{"Gewicht negativ", map[string]any{"planId": planA, "dayId": dayID, "date": "2026-12-01", "sets": map[string]any{"e1": []any{map[string]any{"kg": -1}}}}, "Gewicht: bitte einen Wert zwischen 0 und 1000 angeben."},
		{"Wiederholungen zu hoch", map[string]any{"planId": planA, "dayId": dayID, "date": "2026-12-01", "sets": map[string]any{"e1": []any{map[string]any{"reps": 1001}}}}, "Wiederholungen: bitte einen Wert zwischen 0 und 1000 angeben."},
		{"zu viele Sätze", map[string]any{"planId": planA, "dayId": dayID, "date": "2026-12-01", "sets": map[string]any{"e1": make([]any, 21)}}, "Ungültige Sätze."},
	}
	for _, tt := range logBad {
		if code, r := env.do(t, adm, "POST", baseA+"/logs", tt.body); code != 400 || r["error"] != tt.want {
			t.Errorf("%s: erwartet 400 %q, bekam %d %v", tt.name, tt.want, code, r)
		}
	}
	if env.count(t, `SELECT count(*) FROM training_logs`) != 0 {
		t.Fatal("Logs trotz Fehlern gespeichert")
	}
	// Protokoll ohne Gesundheitswerte
	if env.count(t, `SELECT count(*) FROM audit_log WHERE action LIKE 'member.item.%' AND (details::text LIKE '%Kniebeuge%' OR details::text LIKE '%weight%' OR details::text LIKE '%Kraft%')`) != 0 {
		t.Fatal("Inhalte im Protokoll")
	}
}
