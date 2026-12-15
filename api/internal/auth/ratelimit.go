package auth

import (
	"sync"
	"time"
)

// Limiter zählt Fehlversuche je Schlüssel (z. B. "login:<ip>" oder "login-user:<email>") in einem Zeitfenster.
// Im Speicher, ein API-Prozess (siehe README). Sicher für parallele Requests.
type Limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	now    func() time.Time
	fails  map[string][]time.Time
	calls  int
}

func NewLimiter(max int, window time.Duration) *Limiter {
	return &Limiter{max: max, window: window, now: time.Now, fails: map[string][]time.Time{}}
}

// Blocked meldet, ob der Schlüssel gerade gesperrt ist.
func (l *Limiter) Blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.recent(key)) >= l.max
}

// Allow prüft und reserviert atomar einen Versuch: false = gesperrt. So kann ein Burst paralleler Requests
// das Limit nicht überholen (Prüfen und Zählen in einem Schritt). Nach Erfolg Undo oder Reset aufrufen.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.recent(key)
	if len(r) >= l.max {
		return false
	}
	l.fails[key] = append(r, l.now())
	l.calls++
	if l.calls%256 == 0 {
		l.gc()
	}
	return true
}

// Undo nimmt den zuletzt reservierten Versuch zurück (erfolgreicher Versuch zählt nicht als Fehlversuch).
func (l *Limiter) Undo(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.recent(key)
	if len(r) > 0 {
		l.fails[key] = r[:len(r)-1]
		if len(r) == 1 {
			delete(l.fails, key)
		}
	}
}

// Fail registriert einen Fehlversuch.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fails[key] = append(l.recent(key), l.now())
	l.calls++
	if l.calls%256 == 0 {
		l.gc()
	}
}

// Reset löscht die Fehlversuche (nach erfolgreichem Login).
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, key)
}

func (l *Limiter) recent(key string) []time.Time {
	cut := l.now().Add(-l.window)
	ts := l.fails[key]
	i := 0
	for i < len(ts) && !ts[i].After(cut) {
		i++
	}
	ts = ts[i:]
	if len(ts) == 0 {
		delete(l.fails, key)
		return nil
	}
	l.fails[key] = ts
	return ts
}

// gc entfernt abgelaufene Einträge, damit die Map bei vielen IPs nicht wächst.
func (l *Limiter) gc() {
	for k := range l.fails {
		l.recent(k)
	}
}
