package auth

import (
	"strings"
	"testing"
	"time"
)

func TestHashAndVerify(t *testing.T) {
	h, err := HashPassword("geheim-123")
	if err != nil || !strings.HasPrefix(h, "$argon2id$v=19$m=65536,t=2,p=2$") {
		t.Fatalf("hash: %q %v", h, err)
	}
	if ok, re := VerifyPassword("geheim-123", &h); !ok || re {
		t.Fatalf("verify: ok=%v rehash=%v", ok, re)
	}
	if ok, _ := VerifyPassword("geheim-124", &h); ok {
		t.Fatal("falsches Passwort akzeptiert")
	}
	h2, _ := HashPassword("geheim-123")
	if h == h2 {
		t.Fatal("Salt fehlt")
	}
}

func TestVerifyRejectsGarbageAndNil(t *testing.T) {
	for _, s := range []string{"", "klartext", "$argon2id$v=19$m=99999999,t=2,p=2$AAAA$AAAA", "$argon2id$v=18$m=65536,t=2,p=2$AAAA$AAAA", "scrypt$x$zz"} {
		s := s
		if ok, _ := VerifyPassword("x", &s); ok {
			t.Fatalf("%q akzeptiert", s)
		}
	}
	if ok, _ := VerifyPassword("x", nil); ok {
		t.Fatal("nil akzeptiert")
	}
}

func TestLegacyScrypt(t *testing.T) {
	// Seed-Admin der Mock-API, Passwort "admin"
	s, err := LegacyScryptHash("4d16d77461e4cce2406050acdaff60b8", "efcda23ff7178263b006ae775dbe12d756d28b3fbdd789b4116a2955ea7987098b40dacdfa3ba43280ed8134e2c855e9eb684676ca58c195a74c68110707dc92")
	if err != nil {
		t.Fatal(err)
	}
	if ok, re := VerifyPassword("admin", &s); !ok || !re {
		t.Fatalf("legacy: ok=%v rehash=%v", ok, re)
	}
	if ok, _ := VerifyPassword("admin2", &s); ok {
		t.Fatal("falsches legacy-Passwort akzeptiert")
	}
}

func TestPolicy(t *testing.T) {
	if CheckNewPassword("1234567") == nil || CheckNewPassword(strings.Repeat("x", 201)) == nil || CheckNewPassword("12345678") != nil {
		t.Fatal("Passwortregeln")
	}
}

func TestTokens(t *testing.T) {
	a, ha, _ := NewToken()
	b, _, _ := NewToken()
	if a == b || HashToken(a) != ha || !PlausibleToken(a) || PlausibleToken("a b") || PlausibleToken("short") {
		t.Fatal("token")
	}
}

func TestLimiter(t *testing.T) {
	now := time.Now()
	l := NewLimiter(2, time.Minute)
	l.now = func() time.Time { return now }
	l.Fail("k")
	if l.Blocked("k") {
		t.Fatal("zu früh gesperrt")
	}
	l.Fail("k")
	if !l.Blocked("k") || l.Blocked("andere") {
		t.Fatal("sperre")
	}
	now = now.Add(61 * time.Second)
	if l.Blocked("k") {
		t.Fatal("Fenster läuft nicht ab")
	}
	l.Fail("k")
	l.Fail("k")
	l.Reset("k")
	if l.Blocked("k") {
		t.Fatal("reset")
	}
}
