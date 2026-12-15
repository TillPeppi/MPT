// Package seed importiert die Demo-Daten der Mock-API (web/data/site.json, web/data/seed/*.json) in die Datenbank.
//
//	api seed [-site ../web/data/site.json] [-dir ../web/data/seed] [-reset]
//
// Läuft in einer Transaktion. Ohne -reset nur in eine leere Datenbank (keine Admins vorhanden).
// In production verweigert, außer mit -force.
package seed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"mpt/api/internal/auth"
	"mpt/api/internal/store"
)

type Options struct {
	SitePath string // web/data/site.json
	Dir      string // web/data/seed
	Reset    bool   // vorhandene Daten löschen
}

// Run importiert alles in einer Transaktion. Reihenfolge: Inhalte (Kurse, Produkte) → Admins → Kunden → Buchungen.
func Run(ctx context.Context, pool *pgxpool.Pool, opt Options, log *slog.Logger) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := store.New(tx)

	if opt.Reset {
		if _, err := tx.Exec(ctx, `TRUNCATE members, admins, site_settings, pages, courses, products, news,
			collection_items, slot_overrides, bookings, appointments, plans, training_logs, log_sets,
			measurements, checkups, recaps, orders, order_items, notifications, contact_messages,
			checkins, checkin_stations CASCADE`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `ALTER SEQUENCE order_no_seq RESTART WITH 1001`); err != nil {
			return err
		}
	} else {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM admins`).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return errors.New("Datenbank ist nicht leer (Admins vorhanden). Mit -reset neu befüllen")
		}
	}

	steps := []struct {
		name string
		fn   func(context.Context, pgx.Tx, *store.Queries, Options) error
	}{
		{"inhalte", seedContent},
		{"admins", seedAdmins},
		{"kunden", seedMembers},
		{"buchungen", seedBooking},
	}
	for _, st := range steps {
		if err := st.fn(ctx, tx, q, opt); err != nil {
			return fmt.Errorf("seed %s: %w", st.name, err)
		}
		log.Info("seed", "schritt", st.name)
	}
	if err := q.InsertAudit(ctx, store.InsertAuditParams{ActorType: "system", Action: "seed", Entity: "database", Details: []byte(`{}`)}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// readJSON liest eine JSON-Datei aus opt.Dir.
func readJSON(dir, name string, v any) error {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// legacyPw: Passwort-Feld der Mock-API {algo:"scrypt", salt, hash} → Speicherformat.
type legacyPw struct {
	Algo string `json:"algo"`
	Salt string `json:"salt"`
	Hash string `json:"hash"`
}

func (p *legacyPw) stored() (*string, error) {
	if p == nil || p.Hash == "" {
		return nil, nil
	}
	if p.Algo != "scrypt" {
		return nil, fmt.Errorf("unbekannter Passwort-Algorithmus %q", p.Algo)
	}
	s, err := auth.LegacyScryptHash(p.Salt, p.Hash)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func seedAdmins(ctx context.Context, tx pgx.Tx, _ *store.Queries, opt Options) error {
	var f struct {
		Admins []struct {
			ID                 string    `json:"id"`
			Username           string    `json:"username"`
			Name               string    `json:"name"`
			Active             bool      `json:"active"`
			CreatedAt          string    `json:"createdAt"`
			MustChangePassword bool      `json:"mustChangePassword"`
			Pw                 *legacyPw `json:"pw"`
		} `json:"admins"`
	}
	if err := readJSON(opt.Dir, "admins.json", &f); err != nil {
		return err
	}
	for _, a := range f.Admins {
		pw, err := a.Pw.stored()
		if err != nil {
			return err
		}
		// Seed-Admins sind Chef-Konten (wie vor Einführung der Rollen).
		if _, err := tx.Exec(ctx, `INSERT INTO admins (id, username, name, active, password_hash, must_change_password, role, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, 'owner', $7::timestamptz)`,
			a.ID, a.Username, a.Name, a.Active, pw, a.MustChangePassword, a.CreatedAt); err != nil {
			return err
		}
	}
	return nil
}
