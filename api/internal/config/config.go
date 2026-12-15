// Package config liest die Konfiguration aus Umgebungsvariablen.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	// Env ist "development" oder "production".
	Env string
	// Addr ist die Listen-Adresse, z. B. ":8080".
	Addr string
	// DatabaseURL ist der Postgres-Verbindungsstring.
	DatabaseURL string
	// MigrateOnStart führt beim Start offene Migrationen aus.
	MigrateOnStart bool
	// TrustProxy: X-Forwarded-For übernehmen, aber nur von Absendern aus TrustedProxies.
	TrustProxy bool
	// TrustedProxies: Netze, deren X-Forwarded-For geglaubt wird (Standard bei TRUST_PROXY=true:
	// Loopback und private Netze, z. B. Next.js im selben Docker-Netz).
	TrustedProxies []netip.Prefix
	// LogLevel: debug, info, warn, error.
	LogLevel slog.Level
	// RequestTimeout begrenzt die Laufzeit eines Requests.
	RequestTimeout time.Duration
	// ShutdownTimeout ist die Wartezeit für laufende Requests beim Beenden.
	ShutdownTimeout time.Duration
	// CookieSecure setzt das Secure-Flag der Sitzungs-Cookies (Standard: an in production).
	CookieSecure bool
	// AllowedOrigins: erlaubte Origin-Header für ändernde Requests aus dem Browser (CSRF-Schutz).
	// Requests ohne Origin (Server-zu-Server, z. B. Next.js) sind erlaubt.
	AllowedOrigins []string
	// MemberSessionTTL / AdminSessionTTL: Laufzeit der Sitzungen.
	MemberSessionTTL time.Duration
	AdminSessionTTL  time.Duration
	// InviteTTL: Gültigkeit eines Einladungs-/Reset-Links.
	InviteTTL time.Duration
	// UploadDir: Ablage für hochgeladene Bilder; UploadURLPrefix: öffentlicher Pfad davor.
	UploadDir       string
	UploadURLPrefix string
	// Timezone des Studios (Termine, Fristen).
	Timezone string
}

func (c Config) IsProduction() bool { return c.Env == "production" }

// Load liest die Konfiguration. Pflichtwerte fehlen → Fehler.
func Load() (Config, error) {
	var errs []error
	c := Config{
		Env:              str("APP_ENV", "development"),
		Addr:             str("ADDR", ":8080"),
		DatabaseURL:      os.Getenv("DATABASE_URL"),
		MigrateOnStart:   boolean("MIGRATE_ON_START", false, &errs),
		TrustProxy:       boolean("TRUST_PROXY", false, &errs),
		RequestTimeout:   duration("REQUEST_TIMEOUT", 15*time.Second, &errs),
		ShutdownTimeout:  duration("SHUTDOWN_TIMEOUT", 10*time.Second, &errs),
		AllowedOrigins:   list("ALLOWED_ORIGINS"),
		MemberSessionTTL: duration("MEMBER_SESSION_TTL", 14*24*time.Hour, &errs),
		AdminSessionTTL:  duration("ADMIN_SESSION_TTL", 12*time.Hour, &errs),
		InviteTTL:        duration("INVITE_TTL", 7*24*time.Hour, &errs),
		UploadDir:        str("UPLOAD_DIR", "./uploads"),
		UploadURLPrefix:  str("UPLOAD_URL_PREFIX", "/uploads"),
		Timezone:         str("TZ_STUDIO", "Europe/Berlin"),
	}
	if c.TrustProxy {
		raw := list("TRUSTED_PROXIES")
		if len(raw) == 0 {
			raw = []string{"127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"}
		}
		for _, v := range raw {
			p, err := netip.ParsePrefix(v)
			if err != nil {
				errs = append(errs, fmt.Errorf("TRUSTED_PROXIES: %q ist kein CIDR-Netz", v))
				continue
			}
			c.TrustedProxies = append(c.TrustedProxies, p.Masked())
		}
	}
	c.CookieSecure = boolean("COOKIE_SECURE", c.Env == "production", &errs)
	if c.Env == "production" && !c.CookieSecure {
		errs = append(errs, errors.New("COOKIE_SECURE darf in production nicht false sein"))
	}
	if _, err := time.LoadLocation(c.Timezone); err != nil {
		errs = append(errs, fmt.Errorf("TZ_STUDIO: %w", err))
	}
	if c.Env != "development" && c.Env != "production" {
		errs = append(errs, fmt.Errorf("APP_ENV: %q ist ungültig (development|production)", c.Env))
	}
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL fehlt"))
	}
	if err := c.LogLevel.UnmarshalText([]byte(str("LOG_LEVEL", "info"))); err != nil {
		errs = append(errs, fmt.Errorf("LOG_LEVEL: %w", err))
	}
	return c, errors.Join(errs...)
}

func str(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func boolean(key string, def bool, errs *[]error) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s: %q ist kein Bool-Wert", key, v))
		return def
	}
	return b
}

func duration(key string, def time.Duration, errs *[]error) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		*errs = append(*errs, fmt.Errorf("%s: %q ist keine gültige Dauer (z. B. 15s)", key, v))
		return def
	}
	return d
}

func list(key string) []string {
	var out []string
	for _, v := range strings.Split(os.Getenv(key), ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, strings.TrimRight(v, "/"))
		}
	}
	return out
}
