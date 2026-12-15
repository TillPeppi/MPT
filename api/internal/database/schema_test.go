package database

// Integrationstests für das Schema. Laufen nur mit DATABASE_URL (z. B. `make test` nach `make db-up`),
// sonst werden sie übersprungen. Jeder Lauf legt eine eigene, temporäre Datenbank an und löscht sie danach.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// tempDB legt eine leere Datenbank an, wendet alle Migrationen an und räumt am Ende auf.
func tempDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL nicht gesetzt (make db-up, dann make test)")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Skipf("Datenbank nicht erreichbar: %v", err)
	}
	name := fmt.Sprintf("mpt_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("Testdatenbank anlegen: %v", err)
	}
	cfg, _ := pgxpool.ParseConfig(url)
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
		_ = admin.Close(ctx)
	})
	if err := Migrate(ctx, pool, "up", quiet); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	return pool
}

func mustExec(t *testing.T, db *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := db.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// pgCode liefert den SQLSTATE eines Fehlers (z. B. 23505 = unique_violation).
func pgCode(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

func TestMigrationsRoundTrip(t *testing.T) {
	db := tempDB(t)
	ctx := context.Background()
	if err := Migrate(ctx, db, "reset", quiet); err != nil {
		t.Fatalf("reset: %v", err)
	}
	var n int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name <> 'goose_db_version'`).Scan(&n)
	if n != 0 {
		t.Fatalf("nach reset noch %d Tabellen", n)
	}
	if err := Migrate(ctx, db, "up", quiet); err != nil {
		t.Fatalf("erneut up: %v", err)
	}
}

func TestSchemaRules(t *testing.T) {
	db := tempDB(t)
	ctx := context.Background()

	// IDs: Präfix + 16 Hex
	var id string
	if err := db.QueryRow(ctx, `INSERT INTO members (email, name) VALUES ('a@example.org', 'A') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^m_[0-9a-f]{16}$`).MatchString(id) {
		t.Errorf("Mitglieds-ID %q hat nicht das Format m_<16 hex>", id)
	}
	// E-Mail eindeutig ohne Groß-/Kleinschreibung
	_, err := db.Exec(ctx, `INSERT INTO members (email, name) VALUES ('A@Example.org', 'B')`)
	if pgCode(err) != "23505" {
		t.Errorf("doppelte E-Mail (andere Schreibweise): erwartet unique_violation, got %v", err)
	}

	mustExec(t, db, `INSERT INTO courses (id, day, start_time, title, spots) VALUES ('co1', 2, '18:00', 'Kleingruppe', 6)`)
	book := `INSERT INTO bookings (course_id, date, start_time, title, member_id, name, status, booked_by)
	         VALUES ('co1', '2026-11-24', '18:00', 'Kleingruppe', $1, 'A', $2, 'member')`
	mustExec(t, db, book, id, "booked")
	// Höchstens eine aktive Buchung je Kunde und Termin …
	if _, err := db.Exec(ctx, book, id, "waitlist"); pgCode(err) != "23505" {
		t.Errorf("zweite aktive Buchung: erwartet unique_violation, got %v", err)
	}
	// … stornierte zählen nicht
	mustExec(t, db, `UPDATE bookings SET status = 'cancelled', cancelled_at = now() WHERE member_id = $1`, id)
	mustExec(t, db, book, id, "booked")
	// Storniert ohne Zeitpunkt ist ungültig
	if _, err := db.Exec(ctx, `UPDATE bookings SET status = 'cancelled' WHERE status = 'booked'`); pgCode(err) != "23514" {
		t.Errorf("cancelled ohne cancelled_at: erwartet check_violation, got %v", err)
	}

	// Recap einmal je ISO-Woche, week_start muss ein Montag sein
	recap := `INSERT INTO recaps (member_id, week, week_start, answers, sessions, components, score)
	          VALUES ($1, '2026-W48', $2, '{}', 2, '{}', 70)`
	mustExec(t, db, recap, id, "2026-11-23")
	if _, err := db.Exec(ctx, recap, id, "2026-11-23"); pgCode(err) != "23505" {
		t.Errorf("zweiter Recap derselben Woche: erwartet unique_violation, got %v", err)
	}
	if _, err := db.Exec(ctx, strings.Replace(recap, "W48", "W49", 1), id, "2026-11-24"); pgCode(err) != "23514" {
		t.Errorf("week_start kein Montag: erwartet check_violation, got %v", err)
	}

	// Anfrage-Nummer fortlaufend ab MPT-1001
	var no string
	if err := db.QueryRow(ctx, `INSERT INTO orders (member_id, customer_name, customer_email, total) VALUES ($1, 'A', 'a@example.org', 9.90) RETURNING no`, id).Scan(&no); err != nil {
		t.Fatal(err)
	}
	if no != "MPT-1001" {
		t.Errorf("erste Anfrage-Nummer = %q, erwartet MPT-1001", no)
	}

	mustExec(t, db, `INSERT INTO measurements (member_id, date, weight) VALUES ($1, '2026-11-20', 80)`, id)
	mustExec(t, db, `INSERT INTO plans (id, member_id, title, start_date) VALUES ('pl1', $1, 'Plan', '2026-11-01')`, id)
	mustExec(t, db, `INSERT INTO training_logs (id, plan_id, day_id, date) VALUES ('lg1', 'pl1', 'd1', '2026-11-20')`)
	mustExec(t, db, `INSERT INTO log_sets (log_id, exercise_id, set_no, reps, kg) VALUES ('lg1', 'e1', 1, 8, 60)`)
	mustExec(t, db, `INSERT INTO member_sessions (token_hash, member_id, expires_at) VALUES ('h', $1, now() + interval '1 day')`, id)

	// DSGVO-Löschung: Gesundheits-, Buchungs-, Trainingsdaten und Sitzungen weg, Anfragen anonymisiert
	mustExec(t, db, `DELETE FROM members WHERE id = $1`, id)
	for _, table := range []string{"bookings", "recaps", "measurements", "plans", "training_logs", "log_sets", "member_sessions"} {
		var c int
		_ = db.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&c)
		if c != 0 {
			t.Errorf("%s: nach Löschung des Kunden noch %d Zeilen", table, c)
		}
	}
	var name, email string
	var memberID *string
	_ = db.QueryRow(ctx, `SELECT member_id, customer_name, customer_email FROM orders`).Scan(&memberID, &name, &email)
	if memberID != nil || name != "Gelöschter Kunde" || email != "" {
		t.Errorf("Anfrage nicht anonymisiert: member_id=%v name=%q email=%q", memberID, name, email)
	}
}

// TestEnumsMatchContract vergleicht die CHECK-Werte der Tabellen mit den Enums in openapi.yaml.
func TestEnumsMatchContract(t *testing.T) {
	db := tempDB(t)
	doc, err := openapi3.NewLoader().LoadFromFile("../../openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	schemas := doc.Components.Schemas
	enum := func(schema string, prop ...string) []string {
		s := schemas[schema].Value
		for _, p := range prop {
			s = s.Properties[p].Value
			if s.Enum == nil && len(s.AllOf) == 1 { // nullable allOf-Wrapper
				s = s.AllOf[0].Value
			}
		}
		var out []string
		for _, v := range s.Enum {
			out = append(out, fmt.Sprint(v))
		}
		slices.Sort(out)
		return out
	}
	collections := slices.DeleteFunc(enum("CollectionName"), func(s string) bool {
		return s == "courses" || s == "products" || s == "news" // eigene Tabellen
	})

	cases := []struct {
		table, column string
		want          []string
	}{
		{"bookings", "status", enum("BookingStatus")},
		{"bookings", "booked_by", enum("Booking", "by")},
		{"appointments", "type", enum("AppointmentType")},
		{"appointments", "status", enum("AppointmentStatus")},
		{"appointments", "declined_by", enum("Appointment", "declinedBy")},
		{"plans", "status", enum("Plan", "status")},
		{"orders", "status", enum("OrderStatus")},
		{"news", "audience", enum("NewsAudience")},
		{"collection_items", "collection", collections},
	}
	ctx := context.Background()
	quoted := regexp.MustCompile(`'([^']*)'`)
	for _, c := range cases {
		var def string
		err := db.QueryRow(ctx, `
			SELECT pg_get_constraintdef(con.oid)
			  FROM pg_constraint con
			  JOIN pg_attribute att ON att.attrelid = con.conrelid AND att.attnum = ANY (con.conkey)
			 WHERE con.conrelid = $1::regclass AND con.contype = 'c' AND att.attname = $2
			   AND array_length(con.conkey, 1) = 1`, c.table, c.column).Scan(&def)
		if err != nil {
			t.Errorf("%s.%s: kein CHECK gefunden: %v", c.table, c.column, err)
			continue
		}
		var got []string
		for _, m := range quoted.FindAllStringSubmatch(def, -1) {
			got = append(got, m[1])
		}
		slices.Sort(got)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s.%s: DB %v ≠ Vertrag %v", c.table, c.column, got, c.want)
		}
	}
}
