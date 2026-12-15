package httpapi

import (
	"context"
	"time"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

type bookCreated = struct {
	Date   string               `json:"date"`
	Id     string               `json:"id"`
	Status apigen.BookingStatus `json:"status"`
}

type bookSkipped = struct {
	Date   string `json:"date"`
	Reason string `json:"reason"`
}

// MemberBook: POST /api/member/book. Bucht einen Kurstermin (optional als Serie über mehrere Wochen).
// Ist der Termin voll, landet der Kunde auf der Warteliste. Hat er dort schon einen Eintrag und ist jetzt ein Platz frei,
// wird sein Eintrag bestätigt (so bestätigen Wartende, nachdem sie über einen freien Platz informiert wurden).
func (h *handlers) MemberBook(ctx context.Context, req apigen.MemberBookRequestObject) (apigen.MemberBookResponseObject, error) {
	m, err := h.s.requireMember(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, bookingErrBody
	}
	st, err := h.s.loadSettings(ctx, nil)
	if err != nil {
		return nil, err
	}
	cfg := bookingConfig(st)

	courseID := cleanText(req.Body.CourseId, 64)
	course, err := h.s.q.BkGetCourse(ctx, courseID)
	if isNoRows(err) {
		return nil, Fail(404, "Kurs unbekannt.")
	}
	if err != nil {
		return nil, err
	}
	d0, err := parseDate(req.Body.Date, "Datum")
	if err != nil {
		return nil, err
	}
	weeks := req.Body.Weeks
	if weeks < 1 || weeks > cfg.maxSeries {
		return nil, Fail(400, "Die Serie darf 1 bis "+bookingItoa(cfg.maxSeries)+" Wochen umfassen.")
	}
	if err := bookingWeekdayErr(course, d0); err != nil {
		return nil, err
	}
	now := h.s.now()
	if !h.s.studioDateTime(pgDate(d0), course.StartTime).After(now) {
		return nil, Fail(400, "Dieser Termin liegt in der Vergangenheit.")
	}
	if d0.After(h.s.today().AddDate(0, 0, cfg.weeksAhead*7)) {
		return nil, Fail(400, "Buchungen sind höchstens "+bookingItoa(cfg.weeksAhead)+" Wochen im Voraus möglich.")
	}
	if !bookingAllowed(course, &m) {
		return nil, Fail(403, "Dieser Kurs ist nur für ausgewählte Mitglieder buchbar.")
	}

	res := apigen.BookResult{Ok: true, Created: []bookCreated{}, Skipped: []bookSkipped{}}
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		var seriesID *string
		if weeks > 1 {
			id, err := bookingNewSeriesID()
			if err != nil {
				return err
			}
			seriesID = &id
		}
		dates := make([]time.Time, weeks)
		keys := []string{}
		for i := range dates {
			dates[i] = d0.AddDate(0, 0, 7*i)
			if !bookingIsClosed(st, dates[i].Format(time.DateOnly)) {
				keys = append(keys, bookingSlotKey(course.ID, pgDate(dates[i])))
			}
		}
		if err := bookingLockSlots(ctx, q, keys...); err != nil {
			return err
		}
		for _, d := range dates {
			date := d.Format(time.DateOnly)
			pd := pgDate(d)
			if bookingIsClosed(st, date) {
				res.Skipped = append(res.Skipped, bookSkipped{Date: date, Reason: "Studio geschlossen"})
				continue
			}
			spots, err := bookingSpots(ctx, q, course, pd)
			if err != nil {
				return err
			}
			booked, err := q.BkCountBooked(ctx, store.BkCountBookedParams{CourseID: course.ID, Date: pd})
			if err != nil {
				return err
			}
			full := int(booked) >= spots
			existing, err := q.BkGetActiveForMember(ctx, store.BkGetActiveForMemberParams{CourseID: course.ID, Date: pd, MemberID: &m.ID})
			if err != nil && !isNoRows(err) {
				return err
			}
			if err == nil {
				switch {
				case existing.Status == "waitlist" && !full:
					// Wartender bestätigt: sein Eintrag wird gebucht
					if err := q.BkSetStatus(ctx, store.BkSetStatusParams{ID: existing.ID, Status: "booked"}); err != nil {
						return err
					}
					if err := h.s.audit(ctx, q, memberActor(m), "booking.confirm_waitlist", "booking", existing.ID, map[string]any{"courseId": course.ID, "date": date}); err != nil {
						return err
					}
					res.Created = append(res.Created, bookCreated{Date: date, Id: existing.ID, Status: apigen.BookingStatusBooked})
				case existing.Status == "waitlist":
					res.Skipped = append(res.Skipped, bookSkipped{Date: date, Reason: "bereits auf der Warteliste"})
				default:
					res.Skipped = append(res.Skipped, bookSkipped{Date: date, Reason: "bereits gebucht"})
				}
				continue
			}
			status := "booked"
			if full {
				status = "waitlist"
			}
			b, err := q.BkInsertBooking(ctx, store.BkInsertBookingParams{
				CourseID: course.ID, Date: pd, StartTime: course.StartTime, Title: course.Title,
				MemberID: &m.ID, Name: m.Name, Email: m.Email, Status: status, SeriesID: seriesID, BookedBy: "member",
			})
			if err != nil {
				return err
			}
			if err := h.s.audit(ctx, q, memberActor(m), "booking.create", "booking", b.ID, map[string]any{"courseId": course.ID, "date": date, "status": status, "series": seriesID != nil}); err != nil {
				return err
			}
			res.Created = append(res.Created, bookCreated{Date: date, Id: b.ID, Status: apigen.BookingStatus(status)})
		}
		return nil
	})
	if isUniqueViolation(err) {
		return nil, Fail(409, "Du bist für diesen Termin bereits eingetragen.")
	}
	if err != nil {
		return nil, err
	}
	return apigen.MemberBook200JSONResponse(res), nil
}

// MemberCancel: POST /api/member/cancel. Storniert eine eigene Buchung (oder die künftigen Termine einer Serie).
//
// Regeln (Konzept 04.12.2026): Bis zur Absagefrist (Standard 6 Stunden vor Beginn) normale Absage. Danach, aber vor Kursbeginn,
// ist eine späte Absage möglich: Der Platz wird frei, die Stunde zählt als teilgenommen (late_cancel). Nach Kursbeginn nicht mehr.
// Eine Serien-Absage storniert nur Termine, die noch fristgerecht absagbar sind; späte Absagen gibt es nur einzeln.
func (h *handlers) MemberCancel(ctx context.Context, req apigen.MemberCancelRequestObject) (apigen.MemberCancelResponseObject, error) {
	m, err := h.s.requireMember(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, bookingErrBody
	}
	errNotFound := Fail(404, "Buchung nicht gefunden.")
	id := cleanText(req.Body.Id, 64)
	if id == "" {
		return nil, errNotFound
	}
	st, err := h.s.loadSettings(ctx, nil)
	if err != nil {
		return nil, err
	}
	cfg := bookingConfig(st)
	wantSeries := req.Body.Series != nil && *req.Body.Series

	first, err := h.s.q.BkGetBookingForMember(ctx, store.BkGetBookingForMemberParams{ID: id, MemberID: &m.ID})
	if isNoRows(err) || (err == nil && first.Status == "cancelled") {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	seriesMode := wantSeries && first.SeriesID != nil

	cancelled := 0
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		load := func() ([]store.Booking, error) {
			if seriesMode {
				return q.BkListSeriesForMember(ctx, store.BkListSeriesForMemberParams{SeriesID: first.SeriesID, MemberID: &m.ID})
			}
			return []store.Booking{first}, nil
		}
		cands, err := load()
		if err != nil {
			return err
		}
		keys := make([]string, 0, len(cands))
		for _, b := range cands {
			keys = append(keys, bookingSlotKey(b.CourseID, b.Date))
		}
		if err := bookingLockSlots(ctx, q, keys...); err != nil {
			return err
		}
		// Nach dem Sperren neu lesen (parallele Storno/Nachrücken)
		if seriesMode {
			if cands, err = load(); err != nil {
				return err
			}
		} else {
			cur, err := q.BkGetBookingForMember(ctx, store.BkGetBookingForMemberParams{ID: id, MemberID: &m.ID})
			if isNoRows(err) || (err == nil && cur.Status == "cancelled") {
				return errNotFound
			}
			if err != nil {
				return err
			}
			cands = []store.Booking{cur}
		}

		now := h.s.now()
		hours := time.Duration(cfg.cancelHours * float64(time.Hour))
		type target struct {
			b    store.Booking
			late bool
		}
		var targets []target
		for _, b := range cands {
			start := h.s.bookingStart(b)
			if !start.After(now) {
				continue // läuft/lief schon
			}
			late := b.Status == "booked" && start.Sub(now) < hours
			if late && seriesMode {
				continue
			}
			targets = append(targets, target{b, late})
		}
		if len(targets) == 0 {
			if seriesMode {
				return Fail(400, "Die Serie lässt sich nur bis "+bookingHoursText(cfg.cancelHours)+" vor Kursbeginn absagen. Kurzfristige Termine bitte einzeln absagen; eine späte Absage zählt als teilgenommen.")
			}
			return Fail(400, "Dieser Kurs hat bereits begonnen. Eine Absage ist nicht mehr möglich.")
		}
		for _, t := range targets {
			if err := q.BkCancelBooking(ctx, store.BkCancelBookingParams{CancelledAt: pgTS(now), LateCancel: t.late, ID: t.b.ID}); err != nil {
				return err
			}
			if err := h.s.audit(ctx, q, memberActor(m), "booking.cancel", "booking", t.b.ID, map[string]any{"courseId": t.b.CourseID, "date": dateStr(t.b.Date), "late": t.late, "series": seriesMode}); err != nil {
				return err
			}
			if t.late {
				p := bookingPayload(t.b)
				p["late"] = true
				if err := h.s.notify(ctx, q, m.ID, "booking_cancelled", p); err != nil {
					return err
				}
			}
			cancelled++
		}
		for _, t := range targets {
			if t.b.Status != "booked" {
				continue
			}
			course, err := q.BkGetCourse(ctx, t.b.CourseID)
			if isNoRows(err) {
				continue
			}
			if err != nil {
				return err
			}
			if err := h.s.bookingFreeSeat(ctx, q, cfg.autoPromote, course, t.b.Date); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return apigen.MemberCancel200JSONResponse{Ok: true, Cancelled: cancelled}, nil
}
