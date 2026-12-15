package httpapi

// Gemeinsame Testhelfer für Kundenbereich, Kunden-Akten, Recap und Dashboard (WP3).

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

const memberTestSettings = `{
  "recap": {
    "scale": {"min": 1, "max": 10, "skip": [7]},
    "weights": {"training": 1, "schlaf": 1, "ernaehrung": 1, "energie": 1},
    "maxSessions": 3,
    "questions": [
      {"id": "sleepFast", "type": "yesno", "label": "a", "required": true, "score": "schlaf"},
      {"id": "sleepThrough", "type": "yesno", "label": "b", "required": true, "score": "schlaf"},
      {"id": "sleepRested", "type": "yesno", "label": "c", "required": true, "score": "schlaf"},
      {"id": "sleepQuality", "type": "scale", "label": "d", "required": true, "score": "schlaf"},
      {"id": "energy", "type": "scale", "label": "e", "required": true, "score": "energie"},
      {"id": "nutrition", "type": "scale", "label": "f", "required": true, "score": "ernaehrung"},
      {"id": "training", "type": "scale", "label": "g", "required": true, "score": "training"},
      {"id": "note", "type": "text", "label": "h", "required": false, "score": null}
    ]
  },
  "checkup": {"points": [
    {"id": "fuss1", "label": "Fersen", "group": "Fußgelenk"},
    {"id": "fuss2", "label": "Füße", "group": "Fußgelenk"},
    {"id": "schulter1", "label": "Arme", "group": "Schulter"}
  ]},
  "measure": {"skinfolds": [{"key": "bauch", "label": "Bauch"}, {"key": "brust", "label": "Brust"}],
              "girths": [{"key": "huefte", "label": "Hüfte"}]},
  "hours": {"week": {}, "exceptions": []}
}`

// Freitag, 4.12.2026, 10:00 Studio-Zeit (KW 49, Montag 30.11.)
var memberTestNow = time.Date(2026, 12, 4, 10, 0, 0, 0, time.FixedZone("CET", 3600))

// memberEnv: Testumgebung mit Einstellungen, festgelegter Uhr und der Body-Schlüssel-Middleware (wie im Router vorgesehen).
func memberEnv(t *testing.T) *testEnv {
	t.Helper()
	env := newEnv(t)
	env.h = env.srv.memberBodyKeys(env.h)
	env.setNow(memberTestNow)
	env.exec(t, `INSERT INTO site_settings (id, settings) VALUES (1, $1::jsonb)`, memberTestSettings)
	return env
}

// mget liest verschachtelt aus dekodiertem JSON: Schlüssel (string) oder Index (int).
func mget(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[k]
		case int:
			a, _ := v.([]any)
			if k < 0 || k >= len(a) {
				return nil
			}
			v = a[k]
		}
	}
	return v
}

func mlen(v any) int {
	a, _ := v.([]any)
	return len(a)
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// memberIDOf liest die ID eines Kunden zur E-Mail.
func (e *testEnv) memberID(t *testing.T, email string) string {
	t.Helper()
	var id string
	if err := e.pool.QueryRow(t.Context(), `SELECT id FROM members WHERE email = $1`, email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (e *testEnv) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func wantCode(t *testing.T, what string, got, want int, body any) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: erwartet %d, bekam %d (%s)", what, want, got, fmt.Sprint(body))
	}
}
