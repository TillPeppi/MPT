package httpapi

// Gemeinsame Helfer für Integrationstests gegen eine echte (temporäre) Datenbank.
//
//	env := newEnv(t)                         // Server + leere DB (übersprungen ohne DATABASE_URL)
//	owner := env.admin(t, "chef", roleOwner) // Admin anlegen (Passwort "passwort123"), angemeldet
//	m := env.member(t, "a@b.de")             // Kunde anlegen (Passwort "passwort123"), angemeldet
//	code, body := env.do(t, owner, "GET", "/api/admin/accounts", nil)

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"mpt/api/internal/auth"
	"mpt/api/internal/config"
	"mpt/api/internal/testdb"
)

const testPassword = "passwort123"

type testEnv struct {
	srv  *Server
	h    http.Handler
	pool *pgxpool.Pool
	// clock: aktuelle Testzeit (env.setNow ändert sie)
	clock time.Time
}

// client hält die Cookies eines Nutzers.
type client struct {
	cookies map[string]string
	ip      string
	id      string
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	pool := testdb.New(t)
	cfg := config.Config{
		RequestTimeout: 10 * time.Second, MemberSessionTTL: 14 * 24 * time.Hour, AdminSessionTTL: 12 * time.Hour,
		InviteTTL: 7 * 24 * time.Hour, Timezone: "Europe/Berlin", AllowedOrigins: []string{"http://localhost:3000"},
		UploadDir: t.TempDir(), UploadURLPrefix: "/uploads",
	}
	srv := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), pool, "test")
	env := &testEnv{srv: srv, h: srv.Handler(), pool: pool, clock: time.Now()}
	srv.now = func() time.Time { return env.clock }
	return env
}

func (e *testEnv) setNow(t time.Time) { e.clock = t }

func (e *testEnv) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func anon() *client { return &client{cookies: map[string]string{}, ip: "192.0.2.10"} }

// do schickt einen Request. body: nil, string (roh) oder Wert (wird JSON). Antwort als map (oder roh in "_raw").
func (e *testEnv) do(t *testing.T, c *client, method, path string, body any) (int, map[string]any) {
	t.Helper()
	code, raw := e.doRaw(t, c, method, path, body, nil)
	out := map[string]any{}
	if len(raw) > 0 && json.Unmarshal(raw, &out) != nil {
		out["_raw"] = string(raw)
	}
	return code, out
}

func (e *testEnv) doRaw(t *testing.T, c *client, method, path string, body any, hdr map[string]string) (int, []byte) {
	t.Helper()
	if c == nil {
		c = anon()
	}
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	case []byte:
		rd = bytes.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		rd = bytes.NewReader(j)
	}
	req := httptest.NewRequest(method, path, rd)
	req.RemoteAddr = c.ip + ":1234"
	if rd != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	for k, v := range c.cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	for _, ck := range rec.Result().Cookies() {
		if ck.MaxAge < 0 || ck.Value == "" {
			delete(c.cookies, ck.Name)
		} else {
			c.cookies[ck.Name] = ck.Value
		}
	}
	return rec.Code, rec.Body.Bytes()
}

// admin legt ein Admin-Konto an und meldet es an (Startpasswort bereits geändert).
func (e *testEnv) admin(t *testing.T, username, role string, perms ...string) *client {
	t.Helper()
	h, _ := auth.HashPassword(testPassword)
	var id string
	if perms == nil {
		perms = []string{}
	}
	err := e.pool.QueryRow(context.Background(), `INSERT INTO admins (username, name, password_hash, role, permissions, must_change_password)
		VALUES ($1, $2, $3, $4, $5, false) RETURNING id`, username, "Test "+username, h, role, perms).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	c := anon()
	c.id = id
	if code, b := e.do(t, c, "POST", "/api/admin/login", map[string]any{"username": username, "pass": testPassword}); code != 200 {
		t.Fatalf("admin login %s: %d %v", username, code, b)
	}
	return c
}

// member legt einen aktiven Kunden an und meldet ihn an.
func (e *testEnv) member(t *testing.T, email string) *client {
	t.Helper()
	h, _ := auth.HashPassword(testPassword)
	var id string
	err := e.pool.QueryRow(context.Background(), `INSERT INTO members (email, name, password_hash, tariff)
		VALUES ($1, $2, $3, 'kleingruppe') RETURNING id`, email, "Kunde "+email, h).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	c := anon()
	c.id = id
	if code, b := e.do(t, c, "POST", "/api/member/login", map[string]any{"email": email, "pass": testPassword}); code != 200 {
		t.Fatalf("member login %s: %d %v", email, code, b)
	}
	return c
}
