package httpapi

import (
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// ---------------------------------------------------------------- Texte

// cleanText trimmt, entfernt Steuerzeichen (außer Zeilenumbruch/Tab) und kürzt auf max Zeichen.
func cleanText(v string, max int) string {
	v = strings.TrimSpace(v)
	if !utf8.ValidString(v) {
		v = strings.ToValidUTF8(v, "")
	}
	v = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, v)
	if utf8.RuneCountInString(v) > max {
		v = string([]rune(v)[:max])
		v = strings.TrimSpace(v)
	}
	return v
}

// optText: nil → "", sonst cleanText.
func optText(v *string, max int) string {
	if v == nil {
		return ""
	}
	return cleanText(*v, max)
}

// reqText: Pflichtfeld.
func reqText(v *string, label string, max int) (string, error) {
	t := optText(v, max)
	if t == "" {
		return "", Fail(400, fmt.Sprintf("Bitte %s angeben.", label))
	}
	return t, nil
}

var phoneRe = regexp.MustCompile(`^[0-9+()/\-\s]*$`)

func validPhone(p string) bool { return phoneRe.MatchString(p) }

// normEmail prüft und normalisiert eine E-Mail-Adresse (klein geschrieben).
func normEmail(v string) (string, bool) {
	v = strings.ToLower(cleanText(v, 200))
	if v == "" || strings.ContainsAny(v, " <>\"") {
		return "", false
	}
	a, err := mail.ParseAddress(v)
	if err != nil || a.Address != v || !strings.Contains(v[strings.LastIndex(v, "@"):], ".") {
		return "", false
	}
	return v, true
}

// ---------------------------------------------------------------- Datum/Uhrzeit (Studio-Zeit)

var (
	dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	timeRe = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
)

// parseDate prüft YYYY-MM-DD (echtes Kalenderdatum).
func parseDate(v, label string) (time.Time, error) {
	if !dateRe.MatchString(v) {
		return time.Time{}, Fail(400, label+": bitte ein gültiges Datum angeben.")
	}
	d, err := time.Parse(time.DateOnly, v)
	if err != nil {
		return time.Time{}, Fail(400, label+": bitte ein gültiges Datum angeben.")
	}
	return d, nil
}

// parseClock prüft HH:MM.
func parseClock(v, label string) (pgtype.Time, error) {
	if !timeRe.MatchString(v) {
		return pgtype.Time{}, Fail(400, label+": bitte eine gültige Uhrzeit angeben.")
	}
	h := int64(v[0]-'0')*10 + int64(v[1]-'0')
	m := int64(v[3]-'0')*10 + int64(v[4]-'0')
	return pgtype.Time{Microseconds: (h*60 + m) * 60 * 1e6, Valid: true}, nil
}

func pgDate(t time.Time) pgtype.Date {
	return pgtype.Date{Time: time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), Valid: true}
}

// dateStr: pgtype.Date → "YYYY-MM-DD" ("" bei NULL).
func dateStr(d pgtype.Date) string {
	if !d.Valid {
		return ""
	}
	return d.Time.Format(time.DateOnly)
}

// datePtr: pgtype.Date → *string (nil bei NULL).
func datePtr(d pgtype.Date) *string {
	if !d.Valid {
		return nil
	}
	s := dateStr(d)
	return &s
}

// clockStr: pgtype.Time → "HH:MM".
func clockStr(t pgtype.Time) string {
	if !t.Valid {
		return ""
	}
	min := t.Microseconds / 60e6
	return fmt.Sprintf("%02d:%02d", min/60, min%60)
}

// isoTime: Zeitstempel wie JavaScript toISOString() (UTC, Millisekunden).
func isoTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func tsStr(ts pgtype.Timestamptz) string {
	if !ts.Valid {
		return ""
	}
	return isoTime(ts.Time)
}

func pgTS(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

// studioDateTime: Datum + Uhrzeit in Studio-Zeit → Zeitpunkt.
func (s *Server) studioDateTime(d pgtype.Date, t pgtype.Time) time.Time {
	min := t.Microseconds / 60e6
	return time.Date(d.Time.Year(), d.Time.Month(), d.Time.Day(), int(min/60), int(min%60), 0, 0, s.loc)
}

// today: heutiges Datum in Studio-Zeit (00:00 UTC-Datum für pgtype.Date).
func (s *Server) today() time.Time {
	n := s.now().In(s.loc)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// ---------------------------------------------------------------- DB-Fehler

func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

func isUniqueViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

func isCheckViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && (pe.Code == "23514" || pe.Code == "23503" || pe.Code == "22P02")
}
