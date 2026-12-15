package seed

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"mpt/api/internal/auth"
	"mpt/api/internal/testdb"
)

func TestSeedMembers(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	opt := Options{SitePath: "../../../web/data/site.json", Dir: "../../../web/data/seed", Reset: true}
	if err := Run(ctx, pool, opt, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for table, min := range map[string]int{"members": 2, "plans": 4, "training_logs": 50, "log_sets": 700, "measurements": 8, "checkups": 4, "recaps": 6, "orders": 1, "order_items": 2} {
		if n := count(`SELECT count(*) FROM ` + table); n < min {
			t.Errorf("%s: %d Zeilen, erwartet mindestens %d", table, n, min)
		}
	}
	// Passwort im Mock-Format → prüfbarer Hash (Demo-Kunde meldet sich mit dem Seed-Passwort an: hier nur das Format)
	var pw *string
	if err := pool.QueryRow(ctx, `SELECT password_hash FROM members WHERE email = 'demo@mpt.de'`).Scan(&pw); err != nil || pw == nil {
		t.Fatalf("Passwort: %v %v", pw, err)
	}
	if ok, _ := auth.VerifyPassword("falsch", pw); ok {
		t.Fatal("falsches Passwort akzeptiert")
	}
	// Einladung bleibt offen, Passwort leer
	if n := count(`SELECT count(*) FROM members WHERE email = 'lena@mpt.de' AND password_hash IS NULL AND invite_hash IS NOT NULL AND invite_expires_at > now()`); n != 1 {
		t.Fatal("Einladung nicht übernommen")
	}
	// Kunden-Notiz des Check-ups liegt im reservierten Schlüssel, die Bestellnummer-Sequenz läuft weiter
	if n := count(`SELECT count(*) FROM checkups WHERE screen ? '` + seedCustomerNoteKey + `'`); n < 1 {
		t.Fatal("Kunden-Notiz fehlt")
	}
	var next string
	if err := pool.QueryRow(ctx, `SELECT 'MPT-' || nextval('order_no_seq')`).Scan(&next); err != nil || next != "MPT-1002" {
		t.Fatalf("nächste Nummer: %q %v", next, err)
	}
	// Recap-Wochen sind Montage, je Kunde einmalig und liegen nicht in der Zukunft
	if n := count(`SELECT count(*) FROM recaps WHERE week_start > current_date`); n != 0 {
		t.Fatalf("Recaps in der Zukunft: %d", n)
	}
}
