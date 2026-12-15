// Package httpapi baut den HTTP-Router der MPT-API.
package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5"

	"mpt/api/internal/apigen"
	"mpt/api/internal/auth"
	"mpt/api/internal/config"
	"mpt/api/internal/store"
)

// DB ist der Datenbankzugriff (erfüllt von *pgxpool.Pool).
type DB interface {
	store.DBTX
	Ping(ctx context.Context) error
	Begin(ctx context.Context) (pgx.Tx, error)
}

type Server struct {
	cfg     config.Config
	log     *slog.Logger
	db      DB
	q       *store.Queries
	version string
	loc     *time.Location
	// now ist die Uhr (in Tests austauschbar).
	now func() time.Time

	// Fehlversuche: Login je IP und je Konto, Einladungs-Links je IP (5 in 5 Minuten wie die Mock-API).
	loginIPLimit   *auth.Limiter // je IP
	loginUserLimit *auth.Limiter // je Konto + IP-Netz (/24 bzw. /64), auch Passwortwechsel je Konto
	loginAcctLimit *auth.Limiter // je Konto gesamt (verteilte Angriffe), hohe Schwelle gegen gezieltes Aussperren
	inviteLimit    *auth.Limiter
	checkinLimit   *auth.Limiter // falsche Stations-Codes je Kunde
}

func New(cfg config.Config, log *slog.Logger, db DB, version string) *Server {
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil || cfg.Timezone == "" {
		loc, _ = time.LoadLocation("Europe/Berlin")
	}
	return &Server{
		cfg: cfg, log: log, db: db, q: store.New(db), version: version, loc: loc, now: time.Now,
		loginIPLimit:   auth.NewLimiter(5, 5*time.Minute),
		loginUserLimit: auth.NewLimiter(10, 15*time.Minute),
		loginAcctLimit: auth.NewLimiter(100, time.Hour),
		inviteLimit:    auth.NewLimiter(5, 5*time.Minute),
		checkinLimit:   auth.NewLimiter(10, 10*time.Minute),
	}
}

// inTx führt fn in einer Transaktion aus (Rollback bei Fehler oder Panic).
func (s *Server) inTx(ctx context.Context, fn func(q *store.Queries, tx pgx.Tx) error) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(s.q.WithTx(tx), tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Handler liefert den kompletten Router.
//
//	GET /health        Liveness: Prozess läuft
//	GET /health/ready  Readiness: Datenbank erreichbar
//	/api/...           Fach-Endpunkte aus openapi.yaml (gleiche Pfade wie die Mock-API in web/app/api)
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(s.requestLogger)
	r.Use(s.recoverer)
	r.Use(middleware.Timeout(s.cfg.RequestTimeout))
	r.Use(securityHeaders)
	r.Use(limitBody)
	r.Use(s.memberBodyKeys)
	r.Use(s.originCheck)
	r.Use(s.withRequestInfo)

	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "Nicht gefunden.")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, "Methode nicht erlaubt.")
	})

	r.Get("/health", s.health)
	r.Get("/health/ready", s.ready)
	r.Get("/uploads/{name}", s.serveUpload)

	// Fach-Endpunkte aus openapi.yaml (generiert in internal/apigen). Noch nicht umgesetzte antworten mit 501.
	strict := apigen.NewStrictHandlerWithOptions(&handlers{s: s}, nil, apigen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  s.requestError,
		ResponseErrorHandlerFunc: s.responseError,
	})
	apigen.HandlerWithOptions(strict, apigen.ChiServerOptions{
		BaseURL:          "/api",
		BaseRouter:       r,
		ErrorHandlerFunc: s.requestError,
	})

	return r
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	body := map[string]string{"status": "ok"}
	if !s.cfg.IsProduction() {
		body["version"] = s.version // in production nicht preisgeben
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.Ping(ctx); err != nil {
		s.log.Warn("readiness: datenbank nicht erreichbar", "err", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable", "database": "down"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "database": "up"})
}

// writeJSON schreibt eine JSON-Antwort.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError schreibt das Fehlerformat der Mock-API: {"error": "…"}.
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

type pgxTx = pgx.Tx
