package httpapi

import (
	"encoding/json"
	"testing"
	"time"

	"mpt/api/internal/apigen"
)

// Erwartete Werte stammen aus der Ausführung von computeScore in web/lib/recap.ts (node) mit der Recap-Konfiguration
// aus web/data/site.json (Skala 1–10 ohne 7, maxSessions 3, alle Gewichte 1).
func TestComputeScoreMatchesRecapTS(t *testing.T) {
	var cfg apigen.RecapConfig
	var wrap struct {
		Recap apigen.RecapConfig `json:"recap"`
	}
	if err := json.Unmarshal([]byte(memberTestSettings), &wrap); err != nil {
		t.Fatal(err)
	}
	cfg = wrap.Recap
	tests := []struct {
		name     string
		answers  map[string]any
		sessions int
		want     apigen.RecapScores
		score    int
	}{
		{"gemischt", map[string]any{"sleepFast": true, "sleepThrough": false, "sleepRested": true, "sleepQuality": 8.0, "energy": 6.0, "nutrition": 10.0, "training": 5.0, "note": "x"}, 2,
			apigen.RecapScores{Training: 56, Schlaf: 69, Ernaehrung: 100, Energie: 56}, 70},
		{"alles minimal", map[string]any{"sleepFast": false, "sleepThrough": false, "sleepRested": false, "sleepQuality": 1.0, "energy": 1.0, "nutrition": 1.0, "training": 1.0}, 0,
			apigen.RecapScores{}, 0},
		{"alles maximal, Einheiten über Grenze", map[string]any{"sleepFast": true, "sleepThrough": true, "sleepRested": true, "sleepQuality": 10.0, "energy": 10.0, "nutrition": 10.0, "training": 10.0}, 5,
			apigen.RecapScores{Training: 100, Schlaf: 100, Ernaehrung: 100, Energie: 100}, 100},
		{"nur wenige Antworten", map[string]any{"sleepQuality": 3.0, "energy": 9.0}, 1,
			apigen.RecapScores{Training: 33, Schlaf: 22, Ernaehrung: 0, Energie: 89}, 48},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			comps, score := computeScore(cfg, tt.answers, tt.sessions)
			if comps != tt.want || score != tt.score {
				t.Fatalf("got %+v / %d, want %+v / %d", comps, score, tt.want, tt.score)
			}
		})
	}
}

func TestIsoWeekOfMatchesRecapTS(t *testing.T) {
	loc := time.FixedZone("x", 3600)
	tests := []struct{ day, week, monday string }{
		{"2026-12-04", "2026-W49", "2026-11-30"},
		{"2026-01-01", "2026-W01", "2025-12-29"},
		{"2027-01-03", "2026-W53", "2026-12-28"},
		{"2024-12-30", "2025-W01", "2024-12-30"},
		{"2021-01-03", "2020-W53", "2020-12-28"},
	}
	for _, tt := range tests {
		d, _ := time.ParseInLocation("2006-01-02", tt.day, loc)
		w, m := isoWeekOf(d.Add(12 * time.Hour))
		if w != tt.week || m.Format("2006-01-02") != tt.monday {
			t.Errorf("%s: got %s %s, want %s %s", tt.day, w, m.Format("2006-01-02"), tt.week, tt.monday)
		}
	}
}

func recapAnswers() map[string]any {
	return map[string]any{"sleepFast": true, "sleepThrough": false, "sleepRested": true, "sleepQuality": 8, "energy": 6, "nutrition": 10, "training": 5, "note": "ok"}
}

func TestRecapOncePerWeek(t *testing.T) {
	env := memberEnv(t)
	m := env.member(t, "a@example.de")
	id := env.memberID(t, "a@example.de")
	// zwei Einheiten in KW 49: Montag (vorbei, gebucht) und Mittwoch (Log)
	env.exec(t, `INSERT INTO bookings (course_id, date, start_time, title, member_id, name, status, booked_by)
		VALUES ('c1', '2026-11-30', '17:00', 'Kraft', $1, 'A', 'booked', 'member')`, id)
	env.exec(t, `INSERT INTO plans (id, member_id, title, start_date) VALUES ('pl1', $1, 'P', '2026-11-01')`, id)
	env.exec(t, `INSERT INTO training_logs (id, plan_id, day_id, date) VALUES ('lg1', 'pl1', 'd1', '2026-12-02')`)

	code, b := env.do(t, m, "GET", "/api/member/recap", nil)
	wantCode(t, "recap lesen", code, 200, b)
	if b["currentWeek"] != "2026-W49" || b["currentWeekStart"] != "2026-11-30" || b["current"] != nil {
		t.Fatalf("zustand: %v", b)
	}

	code, b = env.do(t, m, "POST", "/api/member/recap", map[string]any{"answers": recapAnswers()})
	wantCode(t, "recap senden", code, 201, b)
	cur := mget(b, "current")
	// 2 Einheiten, Antworten wie im ersten Beispiel von TestComputeScoreMatchesRecapTS → 70
	if mget(cur, "score") != 70.0 || mget(cur, "sessions") != 2.0 || mget(cur, "week") != "2026-W49" || mget(cur, "components", "schlaf") != 69.0 {
		t.Fatalf("recap: %v", cur)
	}
	if mlen(b["entries"]) != 1 {
		t.Fatalf("entries: %v", b["entries"])
	}

	code, b = env.do(t, m, "POST", "/api/member/recap", map[string]any{"answers": recapAnswers()})
	if code != 409 || b["error"] != "Du hast den Recap für diese Woche schon abgeschickt." {
		t.Fatalf("zweites Mal: %d %v", code, b)
	}
	if n := env.count(t, `SELECT count(*) FROM recaps WHERE member_id = $1`, id); n != 1 {
		t.Fatalf("recaps: %d", n)
	}

	// nächste Woche geht wieder
	env.setNow(memberTestNow.AddDate(0, 0, 7))
	code, b = env.do(t, m, "POST", "/api/member/recap", map[string]any{"answers": recapAnswers()})
	wantCode(t, "nächste Woche", code, 201, b)
	if mget(b, "current", "week") != "2026-W50" || mlen(b["entries"]) != 2 {
		t.Fatalf("W50: %v", b)
	}
}

func TestRecapValidation(t *testing.T) {
	env := memberEnv(t)
	m := env.member(t, "a@example.de")
	bad := func(mod func(a map[string]any), wantErr string) {
		t.Helper()
		a := recapAnswers()
		mod(a)
		code, b := env.do(t, m, "POST", "/api/member/recap", map[string]any{"answers": a})
		if code != 400 || b["error"] != wantErr {
			t.Fatalf("erwartet 400 %q, bekam %d %v", wantErr, code, b)
		}
	}
	bad(func(a map[string]any) { a["energy"] = 7 }, "Bitte wähle einen Wert von 1 bis 10 (ohne 7).")
	bad(func(a map[string]any) { a["energy"] = 11 }, "Bitte wähle einen Wert von 1 bis 10 (ohne 7).")
	bad(func(a map[string]any) { a["energy"] = 5.5 }, "Bitte wähle einen Wert von 1 bis 10 (ohne 7).")
	bad(func(a map[string]any) { a["energy"] = "6" }, "Bitte wähle einen Wert von 1 bis 10 (ohne 7).")
	bad(func(a map[string]any) { delete(a, "nutrition") }, "Bitte beantworte alle Pflichtfragen.")
	bad(func(a map[string]any) { a["sleepFast"] = "ja" }, "Ungültige Antwort bei einer Ja/Nein-Frage.")
	bad(func(a map[string]any) { a["note"] = 5 }, "Ungültige Antwort.")
	// nach Fehlern ist nichts gespeichert
	if n := env.count(t, `SELECT count(*) FROM recaps`); n != 0 {
		t.Fatalf("recaps: %d", n)
	}
	// anonym
	code, _ := env.do(t, nil, "POST", "/api/member/recap", map[string]any{"answers": recapAnswers()})
	if code != 401 {
		t.Fatalf("anonym: %d", code)
	}
	code, _ = env.do(t, nil, "GET", "/api/member/recap", nil)
	if code != 401 {
		t.Fatalf("anonym GET: %d", code)
	}
}
