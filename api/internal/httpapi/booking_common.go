package httpapi

// Gemeinsame Regeln der Kleingruppen-Buchung (Kunden- und Admin-Endpunkte).

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

// Standardwerte, wenn die Einstellungen nichts vorgeben (Konzept vom 04.12.2026: Absagefrist 6 Stunden).
const (
	bookingDefaultWeeksAhead  = 8
	bookingDefaultMaxSeries   = 12
	bookingDefaultCancelHours = 6.0
	bookingMaxSpots           = 100
)

// bookingCfg sind die Buchungsregeln aus settings.booking.
type bookingCfg struct {
	weeksAhead  int
	maxSeries   int
	cancelHours float64
	// autoPromote: true = Warteliste rückt automatisch nach; false/ungesetzt = Wartende werden nur benachrichtigt.
	autoPromote bool
}

func bookingConfig(st apigen.SiteSettings) bookingCfg {
	b := st.Booking
	cfg := bookingCfg{weeksAhead: bookingDefaultWeeksAhead, maxSeries: bookingDefaultMaxSeries, cancelHours: bookingDefaultCancelHours}
	if v, ok := bookingFloat(b.WeeksAhead); ok && v >= 1 && v <= 52 {
		cfg.weeksAhead = int(v)
	}
	if v, ok := bookingFloat(b.MaxSeries); ok && v >= 1 && v <= 52 {
		cfg.maxSeries = int(v)
	}
	if v, ok := bookingFloat(b.CancelHours); ok && v >= 0 && v <= 24*30 {
		cfg.cancelHours = v
	}
	cfg.autoPromote = b.WaitlistAutoPromote != nil && *b.WaitlistAutoPromote
	return cfg
}

func bookingFloat(f *float32) (float64, bool) {
	if f == nil || math.IsNaN(float64(*f)) || math.IsInf(float64(*f), 0) {
		return 0, false
	}
	return float64(*f), true
}

// bookingIsClosed: Schließtag laut settings.hours.exceptions.
func bookingIsClosed(st apigen.SiteSettings, date string) bool {
	if st.Hours.Exceptions == nil {
		return false
	}
	for _, e := range *st.Hours.Exceptions {
		if e.Date == date && e.Closed != nil && *e.Closed {
			return true
		}
	}
	return false
}

// bookingRestricted: Kurs hat eine Zugangsbeschränkung (B-7).
func bookingRestricted(c store.Course) bool {
	return len(c.AllowedTariffs)+len(c.AllowedGroups)+len(c.AllowedMemberIds) > 0
}

// bookingAllowed: B-7. Ohne Beschränkung für alle offen, sonst Tarif, Gruppe oder Mitglieds-ID.
func bookingAllowed(c store.Course, m *store.Member) bool {
	if !bookingRestricted(c) {
		return true
	}
	if m == nil {
		return false
	}
	if slices.Contains(c.AllowedTariffs, m.Tariff) || slices.Contains(c.AllowedMemberIds, m.ID) {
		return true
	}
	for _, g := range c.AllowedGroups {
		if slices.Contains(m.Groups, g) {
			return true
		}
	}
	return false
}

func bookingSlotKey(courseID string, date pgtype.Date) string {
	return "booking|" + courseID + "|" + dateStr(date)
}

// bookingLockSlots sperrt die Termine bis zum Ende der Transaktion (immer in sortierter Reihenfolge, gegen Deadlocks).
func bookingLockSlots(ctx context.Context, q *store.Queries, keys ...string) error {
	slices.Sort(keys)
	for _, k := range slices.Compact(keys) {
		if err := q.BkLockSlot(ctx, k); err != nil {
			return err
		}
	}
	return nil
}

// bookingSpots: Plätze eines Termins = Überschreibung durch den Admin oder Kursstandard.
func bookingSpots(ctx context.Context, q *store.Queries, c store.Course, date pgtype.Date) (int, error) {
	o, err := q.BkGetOverride(ctx, store.BkGetOverrideParams{CourseID: c.ID, Date: date})
	if isNoRows(err) {
		return int(c.Spots), nil
	}
	if err != nil {
		return 0, err
	}
	return int(o.Spots), nil
}

func bookingNewSeriesID() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "s_" + hex.EncodeToString(b), nil
}

func bookingPayload(b store.Booking) map[string]any {
	return map[string]any{"bookingId": b.ID, "courseId": b.CourseID, "date": dateStr(b.Date), "start": clockStr(b.StartTime), "title": b.Title}
}

// bookingFreeSeat wird (unter Sperre des Termins) aufgerufen, wenn ein Platz frei geworden sein kann
// (Storno, späte Storno, mehr Plätze). Frei und Wartende vorhanden:
//   - autoPromote: älteste Wartende rücken nach (Outbox booking_promoted),
//   - sonst: alle Wartenden erfahren vom freien Platz (Outbox waitlist_spot_free) und bestätigen per MemberBook.
func (s *Server) bookingFreeSeat(ctx context.Context, q *store.Queries, auto bool, c store.Course, date pgtype.Date) error {
	spots, err := bookingSpots(ctx, q, c, date)
	if err != nil {
		return err
	}
	booked, err := q.BkCountBooked(ctx, store.BkCountBookedParams{CourseID: c.ID, Date: date})
	if err != nil {
		return err
	}
	free := spots - int(booked)
	if free <= 0 {
		return nil
	}
	wl, err := q.BkListWaitlist(ctx, store.BkListWaitlistParams{CourseID: c.ID, Date: date})
	if err != nil || len(wl) == 0 {
		return err
	}
	if !auto {
		for _, w := range wl {
			if w.MemberID == nil {
				continue
			}
			if err := s.notify(ctx, q, *w.MemberID, "waitlist_spot_free", bookingPayload(w)); err != nil {
				return err
			}
		}
		return nil
	}
	for i := 0; i < free && i < len(wl); i++ {
		w := wl[i]
		if err := q.BkSetStatus(ctx, store.BkSetStatusParams{ID: w.ID, Status: "booked"}); err != nil {
			return err
		}
		if err := s.audit(ctx, q, systemActor, "booking.promote", "booking", w.ID, map[string]any{"auto": true, "courseId": w.CourseID, "date": dateStr(w.Date)}); err != nil {
			return err
		}
		if w.MemberID != nil {
			if err := s.notify(ctx, q, *w.MemberID, "booking_promoted", bookingPayload(w)); err != nil {
				return err
			}
		}
	}
	return nil
}

// bookingStart: Beginn des Kurstermins in Studio-Zeit.
func (s *Server) bookingStart(b store.Booking) time.Time {
	return s.studioDateTime(b.Date, b.StartTime)
}

// bookingErrBody: fehlender Body.
var bookingErrBody = Fail(400, "Ungültige Anfrage.")

func bookingWeekdayErr(c store.Course, d time.Time) error {
	if int(d.Weekday()) != int(c.Day) {
		return Fail(400, "Der Kurs findet an diesem Wochentag nicht statt.")
	}
	return nil
}

func bookingItoa(n int) string { return strconv.Itoa(n) }

// bookingHoursText: „6 Stunden“ / „1 Stunde“ / „1,5 Stunden“.
func bookingHoursText(h float64) string {
	switch {
	case h == 1:
		return "1 Stunde"
	case h == math.Trunc(h):
		return strconv.Itoa(int(h)) + " Stunden"
	default:
		return strings.Replace(strconv.FormatFloat(h, 'f', 1, 64), ".", ",", 1) + " Stunden"
	}
}
