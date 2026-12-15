// Package database verwaltet den Postgres-Pool und die Migrationen.
package database

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"mpt/api/db"
)

// Connect öffnet den Pool und prüft die Verbindung.
func Connect(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("DATABASE_URL ungültig: %w", err)
	}
	cfg.MaxConns = 10
	cfg.MaxConnIdleTime = 5 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("Datenbank-Pool: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("Datenbank nicht erreichbar: %w", err)
	}
	return pool, nil
}

// Migrate führt einen goose-Befehl aus: up, down, status, version, redo, reset.
func Migrate(ctx context.Context, pool *pgxpool.Pool, command string, log *slog.Logger) error {
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	return runGoose(ctx, sqlDB, command, log)
}

func runGoose(ctx context.Context, sqlDB *sql.DB, command string, log *slog.Logger) error {
	migrations, err := fs.Sub(db.Migrations, "migrations")
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations)
	if err != nil {
		return err
	}
	switch command {
	case "up":
		res, err := provider.Up(ctx)
		for _, r := range res {
			log.Info("migration angewendet", "version", r.Source.Version, "datei", r.Source.Path, "dauer", r.Duration)
		}
		return err
	case "down":
		r, err := provider.Down(ctx)
		if r != nil {
			log.Info("migration zurückgerollt", "version", r.Source.Version, "datei", r.Source.Path)
		}
		return err
	case "redo":
		if _, err := provider.Down(ctx); err != nil {
			return err
		}
		_, err := provider.UpByOne(ctx)
		return err
	case "reset":
		_, err := provider.DownTo(ctx, 0)
		return err
	case "status":
		st, err := provider.Status(ctx)
		for _, s := range st {
			applied := "offen"
			if s.State == goose.StateApplied {
				applied = s.AppliedAt.Format(time.DateTime)
			}
			log.Info("migration", "version", s.Source.Version, "datei", s.Source.Path, "angewendet", applied)
		}
		return err
	case "version":
		v, err := provider.GetDBVersion(ctx)
		log.Info("datenbank-version", "version", v)
		return err
	default:
		return fmt.Errorf("unbekannter Migrationsbefehl %q (up|down|redo|reset|status|version)", command)
	}
}
