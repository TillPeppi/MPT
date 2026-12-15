// Command api startet die MPT-API.
//
//	api                 Server starten
//	api migrate <cmd>   Migrationen: up | down | redo | reset | status | version
//	api seed [-reset]   Demo-Daten aus web/data importieren (nicht in production)
//	api create-owner -username chef -name "Vor Nachname"
//	                    Chef-Konto anlegen (Passwort aus MPT_OWNER_PASSWORD oder stdin; muss beim ersten Login geändert werden)
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"mpt/api/internal/auth"
	"mpt/api/internal/config"
	"mpt/api/internal/database"
	"mpt/api/internal/httpapi"
	"mpt/api/internal/seed"
	"mpt/api/internal/store"
)

// version wird beim Build gesetzt: -ldflags "-X main.version=…".
var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Fehler:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("Konfiguration:\n%w", err)
	}
	log := newLogger(cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if len(args) > 0 {
		switch args[0] {
		case "migrate":
			if len(args) != 2 {
				return errors.New("Aufruf: api migrate up|down|redo|reset|status|version")
			}
			return database.Migrate(ctx, pool, args[1], log)
		case "create-owner":
			return createOwner(ctx, pool, args[1:], log)
		case "seed":
			fs := flag.NewFlagSet("seed", flag.ContinueOnError)
			opt := seed.Options{}
			fs.StringVar(&opt.SitePath, "site", "../web/data/site.json", "site.json der Mock-API")
			fs.StringVar(&opt.Dir, "dir", "../web/data/seed", "Ordner mit den Seed-JSON-Dateien")
			fs.BoolVar(&opt.Reset, "reset", false, "vorhandene Daten vorher löschen")
			force := fs.Bool("force", false, "auch in production ausführen")
			if err := fs.Parse(args[1:]); err != nil {
				return err
			}
			if cfg.IsProduction() && !*force {
				return errors.New("seed ist in production gesperrt (nur mit -force)")
			}
			if err := database.Migrate(ctx, pool, "up", log); err != nil {
				return err
			}
			return seed.Run(ctx, pool, opt, log)
		default:
			return fmt.Errorf("unbekannter Befehl %q", args[0])
		}
	}

	if cfg.MigrateOnStart {
		if err := database.Migrate(ctx, pool, "up", log); err != nil {
			return fmt.Errorf("Migration: %w", err)
		}
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           httpapi.New(cfg, log, pool, version).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      cfg.RequestTimeout + 5*time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	// Stündlich aufräumen: abgelaufene Sitzungen, alte Kontaktanfragen
	go func() {
		q := store.New(pool)
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			if err := q.DeleteExpiredSessions(ctx); err != nil && ctx.Err() == nil {
				log.Warn("sitzungen aufräumen", "err", err)
			}
			// Kontaktanfragen nach 180 Tagen löschen (Aufbewahrungsfrist)
			if err := q.DeleteOldContactMessages(ctx); err != nil && ctx.Err() == nil {
				log.Warn("kontaktanfragen aufräumen", "err", err)
			}
			// Vergessene Check-ins schließen, alte Check-ins löschen (13 Monate)
			if err := httpapi.CloseStaleCheckins(ctx, q, time.Now()); err != nil && ctx.Err() == nil {
				log.Warn("check-ins schließen", "err", err)
			}
			if _, err := q.CkDeleteOld(ctx); err != nil && ctx.Err() == nil {
				log.Warn("check-ins aufräumen", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()

	errCh := make(chan error, 1)
	go func() {
		log.Info("api gestartet", "addr", cfg.Addr, "env", cfg.Env, "version", version)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	log.Info("api wird beendet")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("Shutdown: %w", err)
	}
	return <-errCh
}

func newLogger(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	var h slog.Handler = slog.NewTextHandler(os.Stdout, opts)
	if cfg.IsProduction() {
		h = slog.NewJSONHandler(os.Stdout, opts)
	}
	return slog.New(h)
}

// createOwner legt ein Chef-Konto an (sicherer Bootstrap ohne Standardpasswort).
func createOwner(ctx context.Context, pool *pgxpool.Pool, args []string, log *slog.Logger) error {
	fs := flag.NewFlagSet("create-owner", flag.ContinueOnError)
	username := fs.String("username", "", "Benutzername (3–30 Zeichen: a-z 0-9 . _ -)")
	name := fs.String("name", "", "Anzeigename")
	if err := fs.Parse(args); err != nil {
		return err
	}
	u := strings.ToLower(strings.TrimSpace(*username))
	if !regexp.MustCompile(`^[a-z0-9._-]{3,30}$`).MatchString(u) || strings.TrimSpace(*name) == "" {
		return errors.New("Aufruf: api create-owner -username chef -name \"Vor Nachname\"")
	}
	pw := os.Getenv("MPT_OWNER_PASSWORD")
	if pw == "" {
		fmt.Fprint(os.Stderr, "Startpasswort: ")
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return err
		}
		pw = strings.TrimRight(line, "\r\n")
	}
	if err := auth.CheckNewPassword(pw); err != nil {
		return err
	}
	if len(pw) < 12 {
		return errors.New("Chef-Passwort: mindestens 12 Zeichen")
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	if err := database.Migrate(ctx, pool, "up", log); err != nil {
		return err
	}
	q := store.New(pool)
	a, err := q.CreateAdmin(ctx, store.CreateAdminParams{Username: u, Name: strings.TrimSpace(*name), PasswordHash: &hash, Role: "owner", Permissions: []string{}})
	if err != nil {
		return fmt.Errorf("Konto anlegen: %w", err)
	}
	if err := q.InsertAudit(ctx, store.InsertAuditParams{ActorType: "system", Action: "admin.create-owner", Entity: "admin", EntityID: a.ID, Details: []byte(`{}`)}); err != nil {
		return err
	}
	log.Info("chef-konto angelegt", "username", u, "id", a.ID)
	return nil
}
