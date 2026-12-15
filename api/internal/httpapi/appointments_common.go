package httpapi

// PT- und Check-up-Termine: gemeinsame Prüfungen für Kunden- und Admin-Endpunkte.

import (
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

const (
	apptMaxOpen          = 5
	apptNoteMax          = 500
	apptProposalNoteMax  = 300
	apptMinMinutes       = 6 * 60
	apptMaxMinutes       = 21 * 60
	apptDefaultDaysAhead = 60
	// apptCancelHours: Bestätigte PT-Termine kann der Kunde bis 24 Stunden vorher selbst absagen (Konzept 04.12.2026).
	apptCancelHours = 24
)

func apptValidType(t apigen.AppointmentType) bool {
	return t == apigen.AppointmentTypePt || t == apigen.AppointmentTypeCheckup
}

// apptSlot prüft Datum und Uhrzeit eines Terminvorschlags (ohne Fristen).
func apptSlot(ts apigen.TimeSlot, label string) (pgtype.Date, pgtype.Time, error) {
	d, err := parseDate(ts.Date, label)
	if err != nil {
		return pgtype.Date{}, pgtype.Time{}, err
	}
	t, err := parseClock(ts.Start, label)
	if err != nil {
		return pgtype.Date{}, pgtype.Time{}, err
	}
	return pgDate(d), t, nil
}

// apptMemberSlot: Kunden-Anfrage. Vorlauf, Zeitfenster, Schließtag und Öffnungsrahmen 06:00 bis 21:00 Uhr.
func (s *Server) apptMemberSlot(st apigen.SiteSettings, ts apigen.TimeSlot, label string) (pgtype.Date, pgtype.Time, error) {
	d, t, err := apptSlot(ts, label)
	if err != nil {
		return d, t, err
	}
	now := s.now()
	when := s.studioDateTime(d, t)
	lead := float64(st.Appointments.MinLeadHours)
	if lead < 0 || lead > 24*30 || lead != lead {
		lead = 0
	}
	ahead := float64(st.Appointments.DaysAhead)
	if ahead <= 0 || ahead > 730 || ahead != ahead {
		ahead = apptDefaultDaysAhead
	}
	if when.Before(now.Add(time.Duration(lead * float64(time.Hour)))) {
		return d, t, Fail(400, label+": bitte mindestens "+bookingHoursText(lead)+" im Voraus anfragen.")
	}
	if when.After(now.Add(time.Duration(ahead * 24 * float64(time.Hour)))) {
		return d, t, Fail(400, label+": Termine sind höchstens "+bookingItoa(int(ahead))+" Tage im Voraus möglich.")
	}
	if bookingIsClosed(st, ts.Date) {
		return d, t, Fail(400, label+": Das Studio ist an diesem Tag geschlossen.")
	}
	if min := t.Microseconds / 60e6; min < apptMinMinutes || min > apptMaxMinutes {
		return d, t, Fail(400, label+": bitte eine Uhrzeit zwischen 06:00 und 21:00 Uhr wählen.")
	}
	return d, t, nil
}

func apptPayload(a store.Appointment, d pgtype.Date, t pgtype.Time) map[string]any {
	return map[string]any{"appointmentId": a.ID, "type": a.Type, "date": dateStr(d), "start": clockStr(t)}
}

func apptNote(v *string, max int) string {
	return strings.TrimSpace(optText(v, max))
}
