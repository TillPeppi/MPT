package seed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"mpt/api/internal/store"
)

type seedSlot struct {
	Date  string `json:"date"`
	Start string `json:"start"`
	Note  string `json:"note"`
}

// seedBooking: bookings.json → bookings, slot_overrides; appointments.json → appointments.
// Läuft nach Inhalten und Kunden. Wie die Mock-API werden die Datumsangaben um ganze Wochen auf heute verschoben
// (Wochentage bleiben erhalten). Einträge zu unbekannten Kunden werden übersprungen; Buchungen ohne Kunde (memberId null)
// bleiben ohne Konto erhalten.
func seedBooking(ctx context.Context, tx pgx.Tx, _ *store.Queries, opt Options) error {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		loc = time.UTC
	}
	today := time.Now().In(loc)

	var bf struct {
		Base     string `json:"base"`
		Bookings []struct {
			ID           string          `json:"id"`
			CourseID     string          `json:"courseId"`
			Date         string          `json:"date"`
			Start        string          `json:"start"`
			Title        string          `json:"title"`
			MemberID     *string         `json:"memberId"`
			Name         string          `json:"name"`
			Email        string          `json:"email"`
			Status       string          `json:"status"`
			SeriesID     *string         `json:"seriesId"`
			CreatedAt    string          `json:"createdAt"`
			CancelledAt  *string         `json:"cancelledAt"`
			By           string          `json:"by"`
			Attended     *bool           `json:"attended"`
			LateCancel   bool            `json:"lateCancel"`
			Participants json.RawMessage `json:"participants"`
		} `json:"bookings"`
		Overrides []struct {
			CourseID string `json:"courseId"`
			Date     string `json:"date"`
			Spots    int    `json:"spots"`
		} `json:"overrides"`
	}
	if err := readJSON(opt.Dir, "bookings.json", &bf); err != nil {
		return err
	}
	shift, err := seedWeekShift(bf.Base, today)
	if err != nil {
		return fmt.Errorf("bookings.json: %w", err)
	}

	known := map[string]bool{}
	memberKnown := func(id string) (bool, error) {
		if v, ok := known[id]; ok {
			return v, nil
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM members WHERE id = $1)`, id).Scan(&ok); err != nil {
			return false, err
		}
		known[id] = ok
		return ok, nil
	}

	for _, b := range bf.Bookings {
		if b.MemberID != nil {
			ok, err := memberKnown(*b.MemberID)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
		}
		date, err := seedShiftDate(b.Date, shift)
		if err != nil {
			return fmt.Errorf("buchung %s: %w", b.ID, err)
		}
		created, err := seedTimestamp(b.CreatedAt, loc)
		if err != nil {
			return fmt.Errorf("buchung %s: %w", b.ID, err)
		}
		var cancelled *time.Time
		if b.Status == "cancelled" {
			c := created
			if b.CancelledAt != nil {
				if c, err = seedTimestamp(*b.CancelledAt, loc); err != nil {
					return fmt.Errorf("buchung %s: %w", b.ID, err)
				}
			}
			cancelled = &c
		}
		by := b.By
		if by != "admin" {
			by = "member"
		}
		parts := []byte(b.Participants)
		if len(parts) == 0 || string(parts) == "null" {
			parts = []byte("[]")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO bookings (id, course_id, date, start_time, title, member_id, name, email, status,
				series_id, booked_by, attended, participants, created_at, cancelled_at, late_cancel)
			VALUES ($1, $2, $3::date, $4::time, $5, $6, $7, $8, $9, $10, $11, $12, $13::jsonb, $14, $15, $16)
			ON CONFLICT DO NOTHING`,
			b.ID, b.CourseID, date, b.Start, b.Title, b.MemberID, b.Name, b.Email, b.Status,
			b.SeriesID, by, b.Attended, string(parts), created, cancelled, b.LateCancel && b.Status == "cancelled"); err != nil {
			return fmt.Errorf("buchung %s: %w", b.ID, err)
		}
	}
	for _, o := range bf.Overrides {
		date, err := seedShiftDate(o.Date, shift)
		if err != nil {
			return err
		}
		// slot_overrides hat einen Fremdschlüssel auf courses: unbekannte Kurse überspringen
		if _, err := tx.Exec(ctx, `INSERT INTO slot_overrides (course_id, date, spots)
			SELECT $1, $2::date, $3 WHERE EXISTS (SELECT 1 FROM courses WHERE id = $1) ON CONFLICT DO NOTHING`,
			o.CourseID, date, o.Spots); err != nil {
			return fmt.Errorf("slot_override %s: %w", o.CourseID, err)
		}
	}

	var af struct {
		Base         string `json:"base"`
		Appointments []struct {
			ID          string    `json:"id"`
			MemberID    string    `json:"memberId"`
			Name        string    `json:"name"`
			Email       string    `json:"email"`
			Type        string    `json:"type"`
			Status      string    `json:"status"`
			Preferred   seedSlot  `json:"preferred"`
			Alternative *seedSlot `json:"alternative"`
			Note        string    `json:"note"`
			Proposal    *seedSlot `json:"proposal"`
			Confirmed   *seedSlot `json:"confirmed"`
			DeclinedBy  *string   `json:"declinedBy"`
			AdminNote   string    `json:"adminNote"`
			CreatedAt   string    `json:"createdAt"`
			UpdatedAt   string    `json:"updatedAt"`
		} `json:"appointments"`
	}
	if err := readJSON(opt.Dir, "appointments.json", &af); err != nil {
		return err
	}
	shift, err = seedWeekShift(af.Base, today)
	if err != nil {
		return fmt.Errorf("appointments.json: %w", err)
	}
	// slot: Datum verschieben, NULL bleibt NULL
	slot := func(s *seedSlot) (*string, *string, error) {
		if s == nil {
			return nil, nil, nil
		}
		d, err := seedShiftDate(s.Date, shift)
		if err != nil {
			return nil, nil, err
		}
		return &d, &s.Start, nil
	}
	for _, a := range af.Appointments {
		ok, err := memberKnown(a.MemberID)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		pd, ps, err := slot(&a.Preferred)
		if err != nil {
			return fmt.Errorf("termin %s: %w", a.ID, err)
		}
		ad, as, err := slot(a.Alternative)
		if err != nil {
			return fmt.Errorf("termin %s: %w", a.ID, err)
		}
		prd, prs, err := slot(a.Proposal)
		if err != nil {
			return fmt.Errorf("termin %s: %w", a.ID, err)
		}
		cd, cs, err := slot(a.Confirmed)
		if err != nil {
			return fmt.Errorf("termin %s: %w", a.ID, err)
		}
		created, err := seedTimestamp(a.CreatedAt, loc)
		if err != nil {
			return fmt.Errorf("termin %s: %w", a.ID, err)
		}
		updated := created
		if a.UpdatedAt != "" {
			if updated, err = seedTimestamp(a.UpdatedAt, loc); err != nil {
				return fmt.Errorf("termin %s: %w", a.ID, err)
			}
		}
		propNote := ""
		if a.Proposal != nil {
			propNote = a.Proposal.Note
		}
		if _, err := tx.Exec(ctx, `INSERT INTO appointments (id, member_id, name, email, type, status, preferred_date, preferred_start,
				alternative_date, alternative_start, note, proposal_date, proposal_start, proposal_note,
				confirmed_date, confirmed_start, declined_by, admin_note, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7::date, $8::time, $9::date, $10::time, $11, $12::date, $13::time, $14,
				$15::date, $16::time, $17, $18, $19, $20)
			ON CONFLICT DO NOTHING`,
			a.ID, a.MemberID, a.Name, a.Email, a.Type, a.Status, pd, ps, ad, as, a.Note, prd, prs, propNote,
			cd, cs, a.DeclinedBy, a.AdminNote, created, updated); err != nil {
			return fmt.Errorf("termin %s: %w", a.ID, err)
		}
	}
	return nil
}

// seedWeekShift: ganze Wochen (in Tagen) zwischen dem Basisdatum des Seeds und heute, wie weekShiftDays in web/lib/mock-db.ts.
func seedWeekShift(base string, today time.Time) (int, error) {
	if base == "" {
		return 0, nil
	}
	b, err := time.Parse(time.DateOnly, base)
	if err != nil {
		return 0, errors.New("ungültiges Basisdatum")
	}
	t := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	diff := int(t.Sub(b).Hours() / 24)
	weeks := diff / 7
	if diff%7 != 0 && diff < 0 {
		weeks-- // Math.floor
	}
	return weeks * 7, nil
}

func seedShiftDate(s string, days int) (string, error) {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return "", fmt.Errorf("ungültiges Datum %q", s)
	}
	return d.AddDate(0, 0, days).Format(time.DateOnly), nil
}

// seedTimestamp liest Zeitstempel der Mock-Daten (ohne Zeitzone = Studio-Zeit, sonst RFC 3339).
func seedTimestamp(s string, loc *time.Location) (time.Time, error) {
	for _, l := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04:05.000"} {
		if t, err := time.ParseInLocation(l, s, loc); err == nil {
			return t, nil
		}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("ungültiger Zeitstempel %q", s)
}
