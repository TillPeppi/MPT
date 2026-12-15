package httpapi

import (
	"context"
	"sort"
	"strings"
	"time"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

func bookingParticipant(b store.Booking) apigen.AdminParticipant {
	return apigen.AdminParticipant{
		BookingId: b.ID, MemberId: b.MemberID, Name: b.Name, Email: b.Email,
		By: apigen.AdminParticipantBy(b.BookedBy), Attended: b.Attended, CreatedAt: tsStr(b.CreatedAt),
	}
}

// GetAdminBookingsWeek: GET /api/admin/bookings. Wochenübersicht (Montag bis Sonntag) mit Teilnehmenden und Warteliste.
func (h *handlers) GetAdminBookingsWeek(ctx context.Context, req apigen.GetAdminBookingsWeekRequestObject) (apigen.GetAdminBookingsWeekResponseObject, error) {
	if _, err := h.s.requireAdmin(ctx, permStaff); err != nil {
		return nil, err
	}
	st, err := h.s.loadSettings(ctx, nil)
	if err != nil {
		return nil, err
	}
	ref := h.s.today()
	if req.Params.From != nil {
		if ref, err = parseDate(*req.Params.From, "Woche"); err != nil {
			return nil, err
		}
	}
	monday := ref.AddDate(0, 0, -((int(ref.Weekday()) + 6) % 7))
	sunday := monday.AddDate(0, 0, 6)
	rng := store.BkListWeekBookingsParams{FromDate: pgDate(monday), ToDate: pgDate(sunday)}

	courses, err := h.s.q.BkListCourses(ctx)
	if err != nil {
		return nil, err
	}
	bks, err := h.s.q.BkListWeekBookings(ctx, rng)
	if err != nil {
		return nil, err
	}
	ovs, err := h.s.q.BkListOverrides(ctx, store.BkListOverridesParams(rng))
	if err != nil {
		return nil, err
	}
	over := map[string]int{}
	for _, o := range ovs {
		over[bookingSlotKey(o.CourseID, o.Date)] = int(o.Spots)
	}
	byKey := map[string][]store.Booking{}
	for _, b := range bks {
		k := bookingSlotKey(b.CourseID, b.Date)
		byKey[k] = append(byKey[k], b)
	}

	now := h.s.now()
	slots := []apigen.AdminSlot{}
	for i := 0; i < 7; i++ {
		d := monday.AddDate(0, 0, i)
		date := d.Format(time.DateOnly)
		pd := pgDate(d)
		for _, c := range courses {
			if int(c.Day) != int(d.Weekday()) {
				continue
			}
			k := bookingSlotKey(c.ID, pd)
			spots := int(c.Spots)
			v, overridden := over[k]
			if overridden {
				spots = v
			}
			sl := apigen.AdminSlot{
				CourseId: c.ID, Title: c.Title, Date: date, Start: clockStr(c.StartTime), Trainer: c.Trainer, Category: c.Category,
				Spots: spots, BaseSpots: int(c.Spots), Overridden: overridden,
				Past:   !h.s.studioDateTime(pd, c.StartTime).After(now),
				Closed: bookingIsClosed(st, date), Restricted: bookingRestricted(c),
				Participants: []apigen.AdminParticipant{}, Waitlist: []apigen.AdminParticipant{},
			}
			if c.EndTime.Valid {
				sl.End = ptr(clockStr(c.EndTime))
			}
			var booked []store.Booking
			for _, b := range byKey[k] {
				if b.Status == "booked" {
					booked = append(booked, b)
				} else if b.Status == "waitlist" {
					sl.Waitlist = append(sl.Waitlist, bookingParticipant(b)) // bereits nach Anmeldezeit sortiert
				}
			}
			sort.SliceStable(booked, func(a, z int) bool { return strings.ToLower(booked[a].Name) < strings.ToLower(booked[z].Name) })
			for _, b := range booked {
				sl.Participants = append(sl.Participants, bookingParticipant(b))
			}
			slots = append(slots, sl)
		}
	}
	sort.SliceStable(slots, func(a, z int) bool {
		if slots[a].Date != slots[z].Date {
			return slots[a].Date < slots[z].Date
		}
		return slots[a].Start < slots[z].Start
	})
	return apigen.GetAdminBookingsWeek200JSONResponse{From: monday.Format(time.DateOnly), Slots: slots}, nil
}

// AdminBook: POST /api/admin/bookings. Trägt einen Kunden in einen Termin ein. Voll → Warteliste, außer force (Platzzahl überschreiten).
func (h *handlers) AdminBook(ctx context.Context, req apigen.AdminBookRequestObject) (apigen.AdminBookResponseObject, error) {
	a, err := h.s.requireAdmin(ctx, permStaff)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, bookingErrBody
	}
	course, err := h.s.q.BkGetCourse(ctx, cleanText(req.Body.CourseId, 64))
	if isNoRows(err) {
		return nil, Fail(404, "Kurs unbekannt.")
	}
	if err != nil {
		return nil, err
	}
	d, err := parseDate(req.Body.Date, "Datum")
	if err != nil {
		return nil, err
	}
	if err := bookingWeekdayErr(course, d); err != nil {
		return nil, err
	}
	force := req.Body.Force != nil && *req.Body.Force
	pd := pgDate(d)

	var res apigen.AdminBook201JSONResponse
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if err := bookingLockSlots(ctx, q, bookingSlotKey(course.ID, pd)); err != nil {
			return err
		}
		m, err := q.BkGetMember(ctx, cleanText(req.Body.MemberId, 64))
		if isNoRows(err) {
			return Fail(404, "Kunde nicht gefunden.")
		}
		if err != nil {
			return err
		}
		if !m.Active {
			return Fail(400, "Dieser Kunde ist deaktiviert.")
		}
		if _, err := q.BkGetActiveForMember(ctx, store.BkGetActiveForMemberParams{CourseID: course.ID, Date: pd, MemberID: &m.ID}); err == nil {
			return Fail(409, "Dieser Kunde ist für den Termin schon eingetragen.")
		} else if !isNoRows(err) {
			return err
		}
		spots, err := bookingSpots(ctx, q, course, pd)
		if err != nil {
			return err
		}
		booked, err := q.BkCountBooked(ctx, store.BkCountBookedParams{CourseID: course.ID, Date: pd})
		if err != nil {
			return err
		}
		status := "booked"
		if int(booked) >= spots && !force {
			status = "waitlist"
		}
		b, err := q.BkInsertBooking(ctx, store.BkInsertBookingParams{
			CourseID: course.ID, Date: pd, StartTime: course.StartTime, Title: course.Title,
			MemberID: &m.ID, Name: m.Name, Email: m.Email, Status: status, BookedBy: "admin",
		})
		if err != nil {
			return err
		}
		res = apigen.AdminBook201JSONResponse{Id: b.ID, Status: apigen.AdminBook201JSONResponseBodyStatus(status)}
		return h.s.audit(ctx, q, adminActor(a), "booking.admin_create", "booking", b.ID, map[string]any{"courseId": course.ID, "date": req.Body.Date, "memberId": m.ID, "status": status, "force": force})
	})
	if isUniqueViolation(err) {
		return nil, Fail(409, "Dieser Kunde ist für den Termin schon eingetragen.")
	}
	if err != nil {
		return nil, err
	}
	return res, nil
}

// SetAttendance: POST /api/admin/bookings/{id}/attendance. Nur für gebuchte (nicht Warteliste/stornierte) Einträge.
func (h *handlers) SetAttendance(ctx context.Context, req apigen.SetAttendanceRequestObject) (apigen.SetAttendanceResponseObject, error) {
	a, err := h.s.requireAdmin(ctx, permStaff)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, bookingErrBody
	}
	var val *bool
	switch req.Body.Value {
	case apigen.Attended:
		val = ptr(true)
	case apigen.Noshow:
		val = ptr(false)
	case apigen.Open:
	default:
		return nil, Fail(400, "Ungültiger Wert für die Anwesenheit.")
	}
	id := cleanText(req.Id, 64)
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		b, err := q.BkGetBooking(ctx, id)
		if isNoRows(err) || (err == nil && b.Status != "booked") {
			return Fail(404, "Buchung nicht gefunden.")
		}
		if err != nil {
			return err
		}
		if err := q.BkSetAttendance(ctx, store.BkSetAttendanceParams{ID: id, Attended: val}); err != nil {
			return err
		}
		return h.s.audit(ctx, q, adminActor(a), "booking.attendance", "booking", id, map[string]any{"value": string(req.Body.Value)})
	})
	if err != nil {
		return nil, err
	}
	return apigen.SetAttendance200JSONResponse{Attendance: req.Body.Value}, nil
}

// AdminCancelBooking: POST /api/admin/bookings/{id}/cancel. Storniert auch nach der Absagefrist (keine späte Absage, zählt nicht als teilgenommen).
func (h *handlers) AdminCancelBooking(ctx context.Context, req apigen.AdminCancelBookingRequestObject) (apigen.AdminCancelBookingResponseObject, error) {
	a, err := h.s.requireAdmin(ctx, permStaff)
	if err != nil {
		return nil, err
	}
	st, err := h.s.loadSettings(ctx, nil)
	if err != nil {
		return nil, err
	}
	cfg := bookingConfig(st)
	id := cleanText(req.Id, 64)
	first, err := h.s.q.BkGetBooking(ctx, id)
	if isNoRows(err) || (err == nil && first.Status == "cancelled") {
		return nil, Fail(404, "Buchung nicht gefunden.")
	}
	if err != nil {
		return nil, err
	}
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if err := bookingLockSlots(ctx, q, bookingSlotKey(first.CourseID, first.Date)); err != nil {
			return err
		}
		b, err := q.BkGetBooking(ctx, id)
		if isNoRows(err) || (err == nil && b.Status == "cancelled") {
			return Fail(404, "Buchung nicht gefunden.")
		}
		if err != nil {
			return err
		}
		if err := q.BkCancelBooking(ctx, store.BkCancelBookingParams{CancelledAt: pgTS(h.s.now()), ID: id}); err != nil {
			return err
		}
		if err := h.s.audit(ctx, q, adminActor(a), "booking.admin_cancel", "booking", id, map[string]any{"courseId": b.CourseID, "date": dateStr(b.Date), "wasStatus": b.Status}); err != nil {
			return err
		}
		if b.MemberID != nil {
			if err := h.s.notify(ctx, q, *b.MemberID, "booking_cancelled", bookingPayload(b)); err != nil {
				return err
			}
		}
		if b.Status != "booked" {
			return nil
		}
		course, err := q.BkGetCourse(ctx, b.CourseID)
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		return h.s.bookingFreeSeat(ctx, q, cfg.autoPromote, course, b.Date)
	})
	if err != nil {
		return nil, err
	}
	return apigen.AdminCancelBooking200JSONResponse{Ok: true}, nil
}

// PromoteBooking: POST /api/admin/bookings/{id}/promote. Setzt einen Wartelisten-Eintrag auf gebucht (auch über die Platzzahl hinaus).
func (h *handlers) PromoteBooking(ctx context.Context, req apigen.PromoteBookingRequestObject) (apigen.PromoteBookingResponseObject, error) {
	a, err := h.s.requireAdmin(ctx, permStaff)
	if err != nil {
		return nil, err
	}
	id := cleanText(req.Id, 64)
	notFound := Fail(404, "Eintrag auf der Warteliste nicht gefunden.")
	first, err := h.s.q.BkGetBooking(ctx, id)
	if isNoRows(err) || (err == nil && first.Status != "waitlist") {
		return nil, notFound
	}
	if err != nil {
		return nil, err
	}
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if err := bookingLockSlots(ctx, q, bookingSlotKey(first.CourseID, first.Date)); err != nil {
			return err
		}
		b, err := q.BkGetBooking(ctx, id)
		if isNoRows(err) || (err == nil && b.Status != "waitlist") {
			return notFound
		}
		if err != nil {
			return err
		}
		if err := q.BkSetStatus(ctx, store.BkSetStatusParams{ID: id, Status: "booked"}); err != nil {
			return err
		}
		if err := h.s.audit(ctx, q, adminActor(a), "booking.promote", "booking", id, map[string]any{"courseId": b.CourseID, "date": dateStr(b.Date)}); err != nil {
			return err
		}
		if b.MemberID != nil {
			return h.s.notify(ctx, q, *b.MemberID, "booking_promoted", bookingPayload(b))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return apigen.PromoteBooking200JSONResponse{Ok: true}, nil
}

// SetSlotSpots: POST /api/admin/slots/spots. Plätze eines einzelnen Termins ändern (null = Kursstandard).
// Entstehen dadurch freie Plätze, greift die Wartelisten-Regel (nachrücken oder benachrichtigen).
func (h *handlers) SetSlotSpots(ctx context.Context, req apigen.SetSlotSpotsRequestObject) (apigen.SetSlotSpotsResponseObject, error) {
	a, err := h.s.requireAdmin(ctx, permStaff)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, bookingErrBody
	}
	d, err := parseDate(req.Body.Date, "Datum")
	if err != nil {
		return nil, err
	}
	if req.Body.Spots != nil && (*req.Body.Spots < 0 || *req.Body.Spots > bookingMaxSpots) {
		return nil, Fail(400, "Plätze: bitte eine ganze Zahl von 0 bis 100 angeben.")
	}
	st, err := h.s.loadSettings(ctx, nil)
	if err != nil {
		return nil, err
	}
	cfg := bookingConfig(st)
	course, err := h.s.q.BkGetCourse(ctx, cleanText(req.Body.CourseId, 64))
	if isNoRows(err) {
		return nil, Fail(404, "Kurs unbekannt.")
	}
	if err != nil {
		return nil, err
	}
	if err := bookingWeekdayErr(course, d); err != nil {
		return nil, err
	}
	pd := pgDate(d)
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if err := bookingLockSlots(ctx, q, bookingSlotKey(course.ID, pd)); err != nil {
			return err
		}
		if req.Body.Spots == nil || int32(*req.Body.Spots) == course.Spots {
			err = q.BkDeleteOverride(ctx, store.BkDeleteOverrideParams{CourseID: course.ID, Date: pd})
		} else {
			err = q.BkUpsertOverride(ctx, store.BkUpsertOverrideParams{CourseID: course.ID, Date: pd, Spots: int32(*req.Body.Spots)})
		}
		if err != nil {
			return err
		}
		if err := h.s.audit(ctx, q, adminActor(a), "booking.slot_spots", "course", course.ID, map[string]any{"date": req.Body.Date, "reset": req.Body.Spots == nil}); err != nil {
			return err
		}
		return h.s.bookingFreeSeat(ctx, q, cfg.autoPromote, course, pd)
	})
	if err != nil {
		return nil, err
	}
	return apigen.SetSlotSpots200JSONResponse{Ok: true}, nil
}
