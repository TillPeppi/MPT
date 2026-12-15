package httpapi

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"mpt/api/internal/auth"
)

func TestMemberLoginSessionLogout(t *testing.T) {
	env := newEnv(t)
	m := env.member(t, "lena@example.de")

	code, b := env.do(t, m, "GET", "/api/member/session", nil)
	sess, _ := b["session"].(map[string]any)
	if code != 200 || sess == nil || sess["email"] != "lena@example.de" || sess["role"] != "customer" {
		t.Fatalf("session: %d %v", code, b)
	}
	if code, _ := env.do(t, m, "POST", "/api/member/logout", map[string]any{}); code != 200 {
		t.Fatal("logout")
	}
	if _, ok := m.cookies[memberCookie]; ok {
		t.Fatal("Cookie nach Logout noch gesetzt")
	}
	code, b = env.do(t, m, "GET", "/api/member/session", nil)
	if code != 200 || b["session"] != nil {
		t.Fatalf("nach logout: %d %v", code, b)
	}
}

func TestMemberLoginWrongPasswordAndRateLimit(t *testing.T) {
	env := newEnv(t)
	env.member(t, "x@example.de")
	c := anon()
	for i := 0; i < 5; i++ {
		code, b := env.do(t, c, "POST", "/api/member/login", map[string]any{"email": "x@example.de", "pass": "falsch-falsch"})
		if code != 401 || b["error"] != "E-Mail oder Passwort stimmt nicht." {
			t.Fatalf("versuch %d: %d %v", i, code, b)
		}
	}
	// Auch das richtige Passwort wird jetzt (IP gesperrt) abgewiesen
	code, _ := env.do(t, c, "POST", "/api/member/login", map[string]any{"email": "x@example.de", "pass": testPassword})
	if code != 429 {
		t.Fatalf("erwartet 429, got %d", code)
	}
	// Unbekannte E-Mail: gleiche Meldung wie falsches Passwort
	code, b := env.do(t, &client{cookies: map[string]string{}, ip: "192.0.2.99"}, "POST", "/api/member/login",
		map[string]any{"email": "gibtsnicht@example.de", "pass": "irgendwas1"})
	if code != 401 || b["error"] != "E-Mail oder Passwort stimmt nicht." {
		t.Fatalf("unbekannt: %d %v", code, b)
	}
}

func TestCookieFlags(t *testing.T) {
	env := newEnv(t)
	env.member(t, "c@example.de")
	req := httptest.NewRequest("POST", "/api/member/login", strings.NewReader(`{"email":"c@example.de","pass":"`+testPassword+`"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	env.h.ServeHTTP(rec, req)
	sc := rec.Header().Get("Set-Cookie")
	if rec.Code != 200 || !strings.HasPrefix(sc, "mpt_member=") || !strings.Contains(sc, "HttpOnly") ||
		!strings.Contains(sc, "SameSite=Lax") || !strings.Contains(sc, "Max-Age=1209600") || !strings.Contains(sc, "Path=/") {
		t.Fatalf("Cookie: %d %q", rec.Code, sc)
	}
}

func TestInactiveMemberCannotLoginOrUseSession(t *testing.T) {
	env := newEnv(t)
	m := env.member(t, "inaktiv@example.de")
	env.exec(t, `UPDATE members SET active = false WHERE id = $1`, m.id)
	if code, b := env.do(t, m, "GET", "/api/member/session", nil); code != 200 || b["session"] != nil {
		t.Fatalf("Sitzung eines deaktivierten Kunden gilt noch: %v", b)
	}
	if code, _ := env.do(t, anon(), "POST", "/api/member/login", map[string]any{"email": "inaktiv@example.de", "pass": testPassword}); code != 401 {
		t.Fatalf("login inaktiv: %d", code)
	}
}

func TestInviteActivate(t *testing.T) {
	env := newEnv(t)
	tok, hash, _ := auth.NewToken()
	var id string
	if err := env.pool.QueryRow(context.Background(), `INSERT INTO members (email, name, invite_hash, invite_expires_at)
		VALUES ('neu@example.de', 'Neu Kunde', $1, now() + interval '1 day') RETURNING id`, hash).Scan(&id); err != nil {
		t.Fatal(err)
	}
	c := anon()
	code, b := env.do(t, c, "GET", "/api/member/invite?token="+tok, nil)
	if code != 200 || b["email"] != "neu@example.de" {
		t.Fatalf("invite: %d %v", code, b)
	}
	if code, b := env.do(t, c, "POST", "/api/member/activate", map[string]any{"token": tok, "pass": "kurz"}); code != 400 {
		t.Fatalf("kurzes Passwort: %d %v", code, b)
	}
	if code, b := env.do(t, c, "POST", "/api/member/activate", map[string]any{"token": tok, "pass": "neues-passwort"}); code != 200 {
		t.Fatalf("activate: %d %v", code, b)
	}
	if _, ok := c.cookies[memberCookie]; !ok {
		t.Fatal("nach Aktivierung nicht angemeldet")
	}
	// Einladung ist verbraucht
	if code, _ := env.do(t, anon(), "POST", "/api/member/activate", map[string]any{"token": tok, "pass": "nochmal-neu"}); code != 400 {
		t.Fatal("Einladung zweimal einlösbar")
	}
	// Login mit neuem Passwort
	if code, _ := env.do(t, anon(), "POST", "/api/member/login", map[string]any{"email": "NEU@example.de", "pass": "neues-passwort"}); code != 200 {
		t.Fatal("login nach aktivierung")
	}
}

func TestExpiredInvite(t *testing.T) {
	env := newEnv(t)
	tok, hash, _ := auth.NewToken()
	env.exec(t, `INSERT INTO members (email, name, invite_hash, invite_expires_at) VALUES ('alt@example.de', 'Alt', $1, now() - interval '1 minute')`, hash)
	if code, _ := env.do(t, anon(), "GET", "/api/member/invite?token="+tok, nil); code != 400 {
		t.Fatalf("abgelaufene Einladung gültig: %d", code)
	}
}

func TestMemberChangePasswordLogsOutOtherDevices(t *testing.T) {
	env := newEnv(t)
	a := env.member(t, "pw@example.de")
	b := anon()
	if code, _ := env.do(t, b, "POST", "/api/member/login", map[string]any{"email": "pw@example.de", "pass": testPassword}); code != 200 {
		t.Fatal("zweites gerät")
	}
	if code, r := env.do(t, a, "POST", "/api/member/password", map[string]any{"current": "falsch", "new": "neues-passwort"}); code != 400 {
		t.Fatalf("falsches aktuelles pw: %d %v", code, r)
	}
	if code, r := env.do(t, a, "POST", "/api/member/password", map[string]any{"current": testPassword, "new": "neues-passwort"}); code != 200 {
		t.Fatalf("pw ändern: %d %v", code, r)
	}
	if _, r := env.do(t, a, "GET", "/api/member/session", nil); r["session"] == nil {
		t.Fatal("aktuelles Gerät abgemeldet")
	}
	if _, r := env.do(t, b, "GET", "/api/member/session", nil); r["session"] != nil {
		t.Fatal("anderes Gerät noch angemeldet")
	}
}

func TestMemberCookieDoesNotOpenAdmin(t *testing.T) {
	env := newEnv(t)
	m := env.member(t, "k@example.de")
	// Kunden-Token als Admin-Cookie probieren
	m.cookies[adminCookie] = m.cookies[memberCookie]
	if code, _ := env.do(t, m, "GET", "/api/admin/accounts", nil); code != 401 {
		t.Fatalf("Kunden-Token öffnet Admin: %d", code)
	}
}

func TestAdminRolesAndAccounts(t *testing.T) {
	env := newEnv(t)
	owner := env.admin(t, "chef", roleOwner)
	trainer := env.admin(t, "trainer", roleTrainer)

	code, b := env.do(t, owner, "GET", "/api/admin/session", nil)
	sess, _ := b["session"].(map[string]any)
	if code != 200 || sess["role"] != "owner" || len(sess["permissions"].([]any)) != 3 {
		t.Fatalf("owner session: %v", b)
	}
	// Trainer darf keine Konten sehen/anlegen
	if code, _ := env.do(t, trainer, "GET", "/api/admin/accounts", nil); code != 403 {
		t.Fatalf("trainer accounts: %d", code)
	}
	if code, _ := env.do(t, trainer, "POST", "/api/admin/accounts", map[string]any{"username": "hack", "name": "x", "password": "passwort123", "role": "owner"}); code != 403 {
		t.Fatalf("trainer legt Konto an: %d", code)
	}
	// Chef legt Trainer an: Standardrolle trainer, ungültige Rechte abgewiesen
	if code, _ := env.do(t, owner, "POST", "/api/admin/accounts", map[string]any{"username": "neu", "name": "Neu", "password": "passwort123", "permissions": []string{"root"}}); code != 400 {
		t.Fatalf("ungültiges Recht: %d", code)
	}
	code, b = env.do(t, owner, "POST", "/api/admin/accounts", map[string]any{"username": "Neu.Trainer", "name": "Neu", "password": "passwort123", "permissions": []string{"news"}})
	acc, _ := b["account"].(map[string]any)
	if code != 201 || acc["role"] != "trainer" || acc["username"] != "neu.trainer" || acc["mustChangePassword"] != true {
		t.Fatalf("create: %d %v", code, b)
	}
	if code, _ := env.do(t, owner, "POST", "/api/admin/accounts", map[string]any{"username": "neu.trainer", "name": "X", "password": "passwort123"}); code != 409 {
		t.Fatal("doppelter Benutzername")
	}
	// Neues Konto: Startpasswort → nur Passwortwechsel erlaubt
	n := anon()
	if code, _ := env.do(t, n, "POST", "/api/admin/login", map[string]any{"username": "neu.trainer", "pass": "passwort123"}); code != 200 {
		t.Fatal("login neu")
	}
	if code, b := env.do(t, n, "GET", "/api/admin/accounts", nil); code != 403 || !strings.Contains(b["error"].(string), "Startpasswort") {
		t.Fatalf("Startpasswort nicht erzwungen: %d %v", code, b)
	}
	if code, b := env.do(t, n, "POST", "/api/admin/password", map[string]any{"current": "passwort123", "new": "mein-eigenes-pw"}); code != 200 {
		t.Fatalf("pw wechsel: %d %v", code, b)
	}

	// Eigenes Konto nicht deaktivieren / herabstufen; letzter Chef bleibt
	ownerID := owner.id
	if code, _ := env.do(t, owner, "PATCH", "/api/admin/accounts/"+ownerID, map[string]any{"active": false}); code != 400 {
		t.Fatal("eigenes Konto deaktivierbar")
	}
	if code, _ := env.do(t, owner, "PATCH", "/api/admin/accounts/"+ownerID, map[string]any{"role": "trainer"}); code != 400 {
		t.Fatal("eigene Chef-Rolle entziehbar")
	}
	// Trainer deaktivieren → dessen Sitzung endet sofort
	if code, b := env.do(t, owner, "PATCH", "/api/admin/accounts/"+trainer.id, map[string]any{"active": false}); code != 200 {
		t.Fatalf("deaktivieren: %d %v", code, b)
	}
	if _, b := env.do(t, trainer, "GET", "/api/admin/session", nil); b["session"] != nil {
		t.Fatal("deaktivierter Trainer noch angemeldet")
	}
	if code, _ := env.do(t, owner, "PATCH", "/api/admin/accounts/adm_gibtsnicht", map[string]any{"name": "x"}); code != 404 {
		t.Fatal("404 erwartet")
	}
	// Protokoll geschrieben
	var n2 int
	_ = env.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'admin.update'`).Scan(&n2)
	if n2 == 0 {
		t.Fatal("kein Audit-Eintrag")
	}
	// Protokoll ist nur anfügbar
	if _, err := env.pool.Exec(context.Background(), `DELETE FROM audit_log`); err == nil {
		t.Fatal("audit_log löschbar")
	}
}

func TestLegacyScryptLoginRehashes(t *testing.T) {
	env := newEnv(t)
	// Seed-Admin aus web/data/seed/admins.json: Passwort "admin"
	stored, err := auth.LegacyScryptHash("4d16d77461e4cce2406050acdaff60b8",
		"efcda23ff7178263b006ae775dbe12d756d28b3fbdd789b4116a2955ea7987098b40dacdfa3ba43280ed8134e2c855e9eb684676ca58c195a74c68110707dc92")
	if err != nil {
		t.Fatal(err)
	}
	env.exec(t, `INSERT INTO admins (username, name, password_hash, role) VALUES ('admin', 'Administrator', $1, 'owner')`, stored)
	c := anon()
	if code, b := env.do(t, c, "POST", "/api/admin/login", map[string]any{"username": "admin", "pass": "admin"}); code != 200 {
		t.Fatalf("legacy login: %d %v", code, b)
	}
	var h string
	_ = env.pool.QueryRow(context.Background(), `SELECT password_hash FROM admins WHERE username='admin'`).Scan(&h)
	if !strings.HasPrefix(h, "$argon2id$") {
		t.Fatalf("nicht neu gehasht: %s", h)
	}
}

func TestOriginCheckAndBodyLimit(t *testing.T) {
	env := newEnv(t)
	code, _ := env.doRaw(t, anon(), "POST", "/api/member/login", map[string]any{"email": "a@b.de", "pass": "x"}, map[string]string{"Origin": "https://evil.example"})
	if code != 403 {
		t.Fatalf("fremde Origin: %d", code)
	}
	code, _ = env.doRaw(t, anon(), "POST", "/api/member/login", map[string]any{"email": "a@b.de", "pass": "x"}, map[string]string{"Origin": "http://localhost:3000"})
	if code != 401 {
		t.Fatalf("erlaubte Origin: %d", code)
	}
	big := `{"email":"` + strings.Repeat("a", 2<<20) + `","pass":"x"}`
	if code, _ := env.doRaw(t, anon(), "POST", "/api/member/login", big, nil); code != 413 && code != 400 {
		t.Fatalf("zu großer Body: %d", code)
	}
}
