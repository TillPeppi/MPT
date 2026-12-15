package httpapi

import (
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
)

// Paralleler Burst falscher Logins darf das IP-Limit nicht überholen.
func TestLoginBurstIsLimited(t *testing.T) {
	env := newEnv(t)
	env.member(t, "burst@example.de")
	var mu sync.Mutex
	counts := map[int]int{}
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := &client{cookies: map[string]string{}, ip: "198.51.100.7"}
			code, _ := env.do(t, c, "POST", "/api/member/login", map[string]any{"email": "burst@example.de", "pass": "falsch-falsch"})
			mu.Lock()
			counts[code]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if counts[401] > 5 || counts[429] < 25 {
		t.Fatalf("Burst nicht begrenzt: %v", counts)
	}
}

// Ein Angreifer aus einem anderen Netz sperrt das Konto nicht für den echten Nutzer.
func TestAccountLockoutIsPerNetwork(t *testing.T) {
	env := newEnv(t)
	env.member(t, "opfer@example.de")
	for i := 0; i < 12; i++ {
		// jede Anfrage aus anderer IP im selben /24 → Konto+Netz-Limit greift nach 10
		c := &client{cookies: map[string]string{}, ip: "203.0.113." + string(rune('1'+i%9))}
		env.do(t, c, "POST", "/api/member/login", map[string]any{"email": "opfer@example.de", "pass": "falsch-falsch"})
	}
	real := &client{cookies: map[string]string{}, ip: "192.0.2.55"}
	if code, b := env.do(t, real, "POST", "/api/member/login", map[string]any{"email": "opfer@example.de", "pass": testPassword}); code != 200 {
		t.Fatalf("echter Nutzer ausgesperrt: %d %v", code, b)
	}
}

func TestRealClientIP(t *testing.T) {
	env := newEnv(t)
	s := env.srv
	mk := func(remote string, xff ...string) string {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		for _, x := range xff {
			r.Header.Add("X-Forwarded-For", x)
		}
		r.Header.Set("X-Real-IP", "6.6.6.6")
		r.Header.Set("True-Client-IP", "6.6.6.6")
		return s.realClientIP(r)
	}
	// Ohne TRUST_PROXY: Header ignoriert
	if ip := mk("203.0.113.9:1", "1.2.3.4"); ip != "203.0.113.9" {
		t.Fatal(ip)
	}
	s.cfg.TrustProxy = true
	s.cfg.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("127.0.0.0/8")}
	// Fremder Absender: Header ignoriert
	if ip := mk("203.0.113.9:1", "1.2.3.4"); ip != "203.0.113.9" {
		t.Fatal(ip)
	}
	// Vertrauter Proxy: rechter, nicht vertrauter Eintrag; vom Client vorangestellte Werte zählen nicht
	if ip := mk("10.0.0.2:1", "6.6.6.6, 198.51.100.4, 10.0.0.5"); ip != "198.51.100.4" {
		t.Fatal(ip)
	}
	if ip := mk("127.0.0.1:1", "6.6.6.6", "198.51.100.4"); ip != "198.51.100.4" {
		t.Fatal(ip)
	}
	if ip := mk("10.0.0.2:1", "kaputt"); ip != "10.0.0.2" {
		t.Fatal(ip)
	}
	if ip := mk("10.0.0.2:1"); !strings.HasPrefix(ip, "10.") {
		t.Fatal(ip)
	}
}
