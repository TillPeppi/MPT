package seed

import (
	"context"
	"testing"

	"mpt/api/internal/store"
	"mpt/api/internal/testdb"
)

// Importiert die echten Demo-Daten (web/data/seed) in eine leere Test-DB: bekannter Kunde bleibt, unbekannte werden übersprungen.
func TestSeedBooking(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO members (id, email, name) VALUES ('m_de4f38b4', 'demo@mpt.de', 'Demo Mitglied')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO courses (id, day, start_time, title, spots) VALUES ('co5', 2, '16:00', 'Semi-Personal', 4)`); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := seedBooking(ctx, tx, store.New(tx), Options{Dir: "../../../web/data/seed"}); err != nil {
		t.Fatal(err)
	}
	var total, withMember, appts int
	if err := tx.QueryRow(ctx, `SELECT count(*), count(member_id) FROM bookings`).Scan(&total, &withMember); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM appointments`).Scan(&appts); err != nil {
		t.Fatal(err)
	}
	if total != 70 || withMember != 9 || appts != 2 {
		t.Fatalf("bookings=%d mitKunde=%d appointments=%d", total, withMember, appts)
	}
	// Wochentage bleiben beim Verschieben erhalten (co5 liegt dienstags)
	var wrong int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM bookings WHERE course_id = 'co5' AND extract(dow FROM date) <> 2`).Scan(&wrong); err != nil || wrong != 0 {
		t.Fatalf("wochentag: %d %v", wrong, err)
	}
}
