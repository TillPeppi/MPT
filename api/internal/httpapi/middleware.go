package httpapi

import (
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/go-chi/chi/v5/middleware"
)

// requestLogger loggt jeden Request strukturiert (ohne Query-String, damit keine Tokens im Log landen).
func (s *Server) requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)

		status := ww.Status()
		if status == 0 {
			status = http.StatusOK
		}
		level := s.log.Info
		if r.URL.Path == "/health" || r.URL.Path == "/health/ready" {
			level = s.log.Debug
		}
		if status >= 500 {
			level = s.log.Error
		}
		level("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", status,
			"bytes", ww.BytesWritten(),
			"dauer", time.Since(start).Round(time.Microsecond),
			"ip", r.RemoteAddr,
			"request_id", middleware.GetReqID(r.Context()),
		)
	})
}

// recoverer fängt Panics ab und antwortet mit 500 im JSON-Fehlerformat.
func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				s.log.Error("panic", "err", rec, "path", r.URL.Path,
					"request_id", middleware.GetReqID(r.Context()), "stack", string(debug.Stack()))
				writeError(w, http.StatusInternalServerError, "Interner Fehler.")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// securityHeaders setzt Header für eine reine JSON-API.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		h.Set("Cross-Origin-Resource-Policy", "same-site")
		if s := r.TLS; s != nil {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// Größenlimits für Request-Bodies (JSON allgemein, Bild-Upload).
const (
	maxJSONBody   = 1 << 20  // 1 MiB
	maxUploadBody = 10 << 20 // 10 MiB (Bild max. 8 MiB + Multipart-Overhead)
)

// limitBody begrenzt die Body-Größe; zu große Requests scheitern beim Lesen (→ 400).
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := int64(maxJSONBody)
		if r.URL.Path == "/api/admin/upload" {
			limit = maxUploadBody
		}
		if r.ContentLength > limit {
			writeError(w, http.StatusRequestEntityTooLarge, "Die Anfrage ist zu groß.")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

// originCheck: CSRF-Schutz für ändernde Requests aus dem Browser. Schickt der Browser einen Origin-Header,
// muss er in ALLOWED_ORIGINS stehen. Ohne Origin (Server-zu-Server, Next.js, App) ist der Request erlaubt;
// zusätzlich sind die Cookies SameSite=Lax.
func (s *Server) originCheck(next http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, o := range s.cfg.AllowedOrigins {
		allowed[o] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if o := r.Header.Get("Origin"); o != "" && !allowed[strings.TrimRight(o, "/")] {
				writeError(w, http.StatusForbidden, "Anfrage von dieser Herkunft nicht erlaubt.")
				return
			}
			if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				writeError(w, http.StatusForbidden, "Anfrage von dieser Herkunft nicht erlaubt.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
