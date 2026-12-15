package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mpt/api/internal/config"
)

type fakeDB struct {
	DB
	err error
}

func (f fakeDB) Ping(context.Context) error { return f.err }

func newTestServer(dbErr error) http.Handler {
	cfg := config.Config{RequestTimeout: 5 * time.Second}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(cfg, log, fakeDB{err: dbErr}, "test").Handler()
}

func do(t *testing.T, h http.Handler, method, path string) (int, map[string]string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("%s %s: Content-Type = %q", method, path, ct)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("%s %s: kein JSON: %v", method, path, err)
	}
	return rec.Code, body
}

func TestHealth(t *testing.T) {
	code, body := do(t, newTestServer(nil), http.MethodGet, "/health")
	if code != http.StatusOK || body["status"] != "ok" || body["version"] != "test" {
		t.Fatalf("got %d %v", code, body)
	}
}

func TestReady(t *testing.T) {
	code, body := do(t, newTestServer(nil), http.MethodGet, "/health/ready")
	if code != http.StatusOK || body["database"] != "up" {
		t.Fatalf("db up: got %d %v", code, body)
	}
	code, body = do(t, newTestServer(errors.New("boom")), http.MethodGet, "/health/ready")
	if code != http.StatusServiceUnavailable || body["database"] != "down" {
		t.Fatalf("db down: got %d %v", code, body)
	}
}

func doBody(t *testing.T, h http.Handler, method, path, body string) (int, map[string]string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	var out map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: kein JSON: %v (%q)", method, path, err, rec.Body.String())
	}
	return rec.Code, out
}

// Alle Spec-Endpunkte sind registriert und antworten bis zur Umsetzung mit 501.
// Geschützte Endpunkte ohne Cookie → 401 (ohne Datenbankzugriff).
func TestProtectedRoutesRequireLogin(t *testing.T) {
	h := newTestServer(nil)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/member/book", `{"courseId":"c1","date":"2026-11-24","weeks":1}`},
		{http.MethodGet, "/api/member/me", ""},
		{http.MethodPatch, "/api/admin/orders/o1", `{"status":"bereit"}`},
		{http.MethodDelete, "/api/admin/members/m1/logs/l1?plan=p1", ""},
		{http.MethodGet, "/api/admin/accounts", ""},
	} {
		code, body := doBody(t, h, c.method, c.path, c.body)
		if code != http.StatusUnauthorized || body["error"] == "" {
			t.Errorf("%s %s: got %d %v", c.method, c.path, code, body)
		}
	}
}

// Kaputtes JSON → 400 im Fehlerformat der Mock-API.
func TestInvalidBody(t *testing.T) {
	code, body := doBody(t, newTestServer(nil), http.MethodPost, "/api/member/book", `{kaputt`)
	if code != http.StatusBadRequest || body["error"] != "Ungültige Anfrage." {
		t.Fatalf("got %d %v", code, body)
	}
}

func TestErrorFormat(t *testing.T) {
	code, body := do(t, newTestServer(nil), http.MethodGet, "/api/gibt-es-nicht")
	if code != http.StatusNotFound || body["error"] == "" {
		t.Fatalf("404: got %d %v", code, body)
	}
	code, body = do(t, newTestServer(nil), http.MethodPost, "/health")
	if code != http.StatusMethodNotAllowed || body["error"] == "" {
		t.Fatalf("405: got %d %v", code, body)
	}
}
