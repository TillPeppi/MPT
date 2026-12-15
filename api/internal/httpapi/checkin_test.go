package httpapi

import (
	"strings"
	"testing"
)

// checkinSetup: Chef legt eine Station an, Trainer legt Plan für Kunden an.
func checkinSetup(t *testing.T) (env *testEnv, owner, trainer, cust *client, token, planID, dayID string) {
	t.Helper()
	env = memberEnv(t)
	owner = env.admin(t, "chef", roleOwner)
	trainer = env.admin(t, "trainer", roleTrainer)
	cust = env.member(t, "k@example.de")
	code, b := env.do(t, owner, "POST", "/api/admin/checkin-stations", map[string]any{"name": "Eingang"})
	wantCode(t, "station", code, 201, b)
	token = b["token"].(string)
	code, b = env.do(t, trainer, "POST", "/api/admin/members/"+cust.id+"/plans", testPlanBody())
	wantCode(t, "plan", code, 201, b)
	planID = b["id"].(string)
	_, d := env.do(t, trainer, "GET", "/api/admin/members/"+cust.id, nil)
	dayID = mget(d, "plans", 0, "days", 0, "id").(string)
	return
}

func logBody(planID, dayID, date string) map[string]any {
	return map[string]any{"planId": planID, "dayId": dayID, "date": date, "note": "selbst",
		"sets": map[string]any{"e1": []any{map[string]any{"reps": 8, "kg": 50}}}}
}

func TestCheckinBlocksSelfLoggingUntilCheckout(t *testing.T) {
	env, _, trainer, cust, token, planID, dayID := checkinSetup(t)

	code, b := env.do(t, cust, "GET", "/api/member/checkin", nil)
	wantCode(t, "status", code, 200, b)
	if b["checkedIn"] != false || b["canLog"] != true || b["reason"] != nil {
		t.Fatalf("status vorher: %v", b)
	}

	// Falscher Code
	code, b = env.do(t, cust, "POST", "/api/member/checkin", map[string]any{"token": "falsch"})
	wantCode(t, "falscher code", code, 400, b)
	code, b = env.do(t, cust, "POST", "/api/member/checkin", map[string]any{"token": strings.Repeat("A", 43)})
	wantCode(t, "unbekannter code", code, 400, b)

	// Einchecken (zweimal: idempotent, kein zweiter Check-in)
	for i := 0; i < 2; i++ {
		code, b = env.do(t, cust, "POST", "/api/member/checkin", map[string]any{"token": token})
		wantCode(t, "checkin", code, 200, b)
	}
	if b["checkedIn"] != true || b["canLog"] != false || !strings.Contains(b["reason"].(string), "Auschecken") || b["since"] == nil {
		t.Fatalf("status eingecheckt: %v", b)
	}
	var n int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM checkins`).Scan(&n)
	if n != 1 {
		t.Fatalf("check-ins: %d", n)
	}

	// Eingecheckt: Kunde darf nicht eintragen, Trainer schon (PT auf dem iPad)
	code, b = env.do(t, cust, "POST", "/api/member/logs", logBody(planID, dayID, "2026-12-04"))
	wantCode(t, "eintragen eingecheckt", code, 403, b)
	code, b = env.do(t, trainer, "POST", "/api/admin/members/"+cust.id+"/logs", logBody(planID, dayID, "2026-12-03"))
	wantCode(t, "trainer trägt ein", code, 201, b)
	coachLog := b["id"].(string)

	// Trainer sieht den Kunden in der Tagesliste
	code, b = env.do(t, trainer, "GET", "/api/admin/checkins", nil)
	wantCode(t, "liste", code, 200, b)
	if mlen(b["checkins"]) != 1 || mget(b, "checkins", 0, "station") != "Eingang" || mget(b, "checkins", 0, "checkedOutAt") != nil {
		t.Fatalf("liste: %v", b)
	}

	// Auschecken → eintragen erlaubt
	code, b = env.do(t, cust, "POST", "/api/member/checkout", nil)
	wantCode(t, "checkout", code, 200, b)
	if b["checkedIn"] != false || b["canLog"] != true {
		t.Fatalf("status nach checkout: %v", b)
	}
	code, b = env.do(t, cust, "POST", "/api/member/logs", logBody(planID, dayID, "2026-12-04"))
	wantCode(t, "eintragen", code, 201, b)
	ownLog := b["id"].(string)

	_, me := env.do(t, cust, "GET", "/api/member/me", nil)
	by := map[string]any{}
	for i := 0; i < mlen(mget(me, "plans", 0, "logs")); i++ {
		by[mget(me, "plans", 0, "logs", i, "id").(string)] = mget(me, "plans", 0, "logs", i, "enteredBy")
	}
	if by[ownLog] != "member" || by[coachLog] != "admin" {
		t.Fatalf("enteredBy: %v", by)
	}

	// Eintrag des Trainers: weder ändern noch löschen
	body := logBody(planID, dayID, "2026-12-03")
	body["id"] = coachLog
	code, b = env.do(t, cust, "POST", "/api/member/logs", body)
	wantCode(t, "trainer-eintrag ändern", code, 403, b)
	code, b = env.do(t, cust, "DELETE", "/api/member/logs/"+coachLog, nil)
	wantCode(t, "trainer-eintrag löschen", code, 403, b)

	// Datum außerhalb des Fensters
	code, b = env.do(t, cust, "POST", "/api/member/logs", logBody(planID, dayID, "2026-12-05"))
	wantCode(t, "zukunft", code, 400, b)
	code, b = env.do(t, cust, "POST", "/api/member/logs", logBody(planID, dayID, "2026-11-19"))
	wantCode(t, "zu alt", code, 400, b)

	// Eigenen Eintrag ändern und löschen
	body = logBody(planID, dayID, "2026-12-02")
	body["id"] = ownLog
	code, b = env.do(t, cust, "POST", "/api/member/logs", body)
	wantCode(t, "eigenen ändern", code, 201, b)
	code, b = env.do(t, cust, "DELETE", "/api/member/logs/"+ownLog, nil)
	wantCode(t, "eigenen löschen", code, 200, b)

	// Fremder Kunde: Plan und Log nicht sichtbar
	other := env.member(t, "x@example.de")
	code, b = env.do(t, other, "POST", "/api/member/logs", logBody(planID, dayID, "2026-12-04"))
	wantCode(t, "fremder plan", code, 404, b)
	code, b = env.do(t, other, "DELETE", "/api/member/logs/"+coachLog, nil)
	wantCode(t, "fremder log", code, 404, b)

	// Kunden-Aktionen stehen ohne Namen im Protokoll
	var named int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_log WHERE actor_type = 'member' AND actor_name <> ''`).Scan(&named)
	if named != 0 {
		t.Fatalf("protokoll mit namen: %d", named)
	}
}

func TestCheckinSwitchAndSelfTracking(t *testing.T) {
	env, owner, trainer, cust, token, planID, dayID := checkinSetup(t)

	// Schalter an: eingecheckt eintragen erlaubt
	code, b := env.do(t, owner, "PUT", "/api/admin/settings/training", map[string]any{"settings": map[string]any{"training": map[string]any{"allowLogDuringSession": true, "autoCheckoutHours": 2}}})
	wantCode(t, "schalter", code, 200, b)
	code, b = env.do(t, cust, "POST", "/api/member/checkin", map[string]any{"token": token})
	wantCode(t, "checkin", code, 200, b)
	if b["checkedIn"] != true || b["canLog"] != true {
		t.Fatalf("mit schalter: %v", b)
	}
	code, b = env.do(t, cust, "POST", "/api/member/logs", logBody(planID, dayID, "2026-12-04"))
	wantCode(t, "eintragen mit schalter", code, 201, b)

	// Trainer schaltet Selbst-Eintragen für den Kunden aus
	code, b = env.do(t, trainer, "PUT", "/api/admin/members/"+cust.id, map[string]any{"selfTracking": false})
	wantCode(t, "selfTracking aus", code, 200, b)
	_, d := env.do(t, trainer, "GET", "/api/admin/members/"+cust.id, nil)
	if mget(d, "member", "selfTracking") != false {
		t.Fatalf("selfTracking: %v", mget(d, "member"))
	}
	code, b = env.do(t, cust, "POST", "/api/member/logs", logBody(planID, dayID, "2026-12-04"))
	wantCode(t, "selfTracking aus", code, 403, b)
	if !strings.Contains(b["error"].(string), "Trainer") {
		t.Fatalf("text: %v", b)
	}

	// Vergessenes Auschecken: nach 2 Stunden gilt der Check-in als beendet
	env.exec(t, `UPDATE checkins SET checked_in_at = $1::timestamptz - interval '3 hours'`, memberTestNow)
	code, b = env.do(t, cust, "GET", "/api/member/checkin", nil)
	wantCode(t, "status", code, 200, b)
	if b["checkedIn"] != false {
		t.Fatalf("abgelaufen: %v", b)
	}
	_, b = env.do(t, trainer, "GET", "/api/admin/checkins", nil)
	if mget(b, "checkins", 0, "outSource") != "auto" {
		t.Fatalf("liste abgelaufen: %v", b)
	}
	if err := CloseStaleCheckins(t.Context(), env.srv.q, memberTestNow); err != nil {
		t.Fatal(err)
	}
	var open int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM checkins WHERE checked_out_at IS NULL`).Scan(&open)
	if open != 0 {
		t.Fatalf("offen nach job: %d", open)
	}
}

func TestCheckinStationsAndStaff(t *testing.T) {
	env, owner, trainer, cust, token, _, _ := checkinSetup(t)

	// Nur der Chef verwaltet Stationen; Token wird nie wieder ausgeliefert
	code, b := env.do(t, trainer, "GET", "/api/admin/checkin-stations", nil)
	wantCode(t, "trainer stationen", code, 403, b)
	code, b = env.do(t, owner, "GET", "/api/admin/checkin-stations", nil)
	wantCode(t, "stationen", code, 200, b)
	stID := mget(b, "stations", 0, "id").(string)
	if mlen(b["stations"]) != 1 || mget(b, "stations", 0, "token") != nil || mget(b, "stations", 0, "tokenHash") != nil {
		t.Fatalf("stationen: %v", b)
	}
	code, b = env.do(t, owner, "POST", "/api/admin/checkin-stations", map[string]any{"name": "  "})
	wantCode(t, "name leer", code, 400, b)

	// Neues Token: altes ungültig
	code, b = env.do(t, owner, "POST", "/api/admin/checkin-stations/"+stID, map[string]any{"rotateToken": true})
	wantCode(t, "rotate", code, 200, b)
	newTok := b["token"].(string)
	code, b = env.do(t, cust, "POST", "/api/member/checkin", map[string]any{"token": token})
	wantCode(t, "altes token", code, 400, b)
	// Deaktiviert: auch neues ungültig
	code, b = env.do(t, owner, "POST", "/api/admin/checkin-stations/"+stID, map[string]any{"active": false})
	wantCode(t, "deaktivieren", code, 200, b)
	if b["token"] != nil || mget(b, "station", "active") != false {
		t.Fatalf("deaktivieren: %v", b)
	}
	code, b = env.do(t, cust, "POST", "/api/member/checkin", map[string]any{"token": newTok})
	wantCode(t, "inaktive station", code, 400, b)

	// Trainer checkt von Hand ein und aus
	code, b = env.do(t, trainer, "POST", "/api/admin/checkins", map[string]any{"memberId": cust.id, "action": "in"})
	wantCode(t, "staff in", code, 200, b)
	_, b = env.do(t, cust, "GET", "/api/member/checkin", nil)
	if b["checkedIn"] != true {
		t.Fatalf("staff in: %v", b)
	}
	code, b = env.do(t, trainer, "POST", "/api/admin/checkins", map[string]any{"memberId": cust.id, "action": "out"})
	wantCode(t, "staff out", code, 200, b)
	_, b = env.do(t, trainer, "GET", "/api/admin/checkins?date=2026-12-04", nil)
	if mlen(b["checkins"]) != 1 || mget(b, "checkins", 0, "source") != "staff" || mget(b, "checkins", 0, "outSource") != "staff" {
		t.Fatalf("liste staff: %v", b)
	}
	_, b = env.do(t, trainer, "GET", "/api/admin/checkins?date=2026-12-03", nil)
	if mlen(b["checkins"]) != 0 {
		t.Fatalf("anderer tag: %v", b)
	}
	code, b = env.do(t, trainer, "POST", "/api/admin/checkins", map[string]any{"memberId": "gibtsnicht", "action": "in"})
	wantCode(t, "unbekannter kunde", code, 404, b)
	code, b = env.do(t, trainer, "POST", "/api/admin/checkins", map[string]any{"memberId": cust.id, "action": "kaputt"})
	wantCode(t, "falsche aktion", code, 400, b)

	// Kunde ohne Login
	code, b = env.do(t, anon(), "POST", "/api/member/checkin", map[string]any{"token": newTok})
	wantCode(t, "anonym", code, 401, b)
}

func TestCheckinRateLimit(t *testing.T) {
	env, _, _, cust, token, _, _ := checkinSetup(t)
	for i := 0; i < 10; i++ {
		code, b := env.do(t, cust, "POST", "/api/member/checkin", map[string]any{"token": strings.Repeat("B", 43)})
		wantCode(t, "falsch", code, 400, b)
	}
	code, b := env.do(t, cust, "POST", "/api/member/checkin", map[string]any{"token": token})
	wantCode(t, "gesperrt", code, 429, b)
}
