package httpapi

// Admin-Dashboard (Regeln wie mock-admin-backend.ts: dashboard): heutige Kurse mit Belegung,
// offene Terminanfragen, neue Shop-Anfragen, fällige Messungen der nächsten 7 Tage.

import (
	"context"

	"mpt/api/internal/apigen"
)

// appendZero hängt einen Nullwert an und liefert einen Zeiger darauf (für die namenlosen Struct-Typen der Spec).
func appendZero[T any](s []T) ([]T, *T) {
	var z T
	s = append(s, z)
	return s, &s[len(s)-1]
}

// emptyLike liefert eine leere, nicht-nil Liste desselben Typs (JSON `[]` statt `null`).
func emptyLike[T any](_ []T) []T { return make([]T, 0) }

// GetAdminDashboard: GET /api/admin/dashboard
func (h *handlers) GetAdminDashboard(ctx context.Context, _ apigen.GetAdminDashboardRequestObject) (apigen.GetAdminDashboardResponseObject, error) {
	s := h.s
	adm, err := s.requireAdmin(ctx, permStaff)
	if err != nil {
		return nil, err
	}
	q := s.q
	today := s.today()
	day := pgDate(today)
	out := apigen.DashboardData{Today: today.Format("2006-01-02")}

	st, err := s.loadSettings(ctx, q)
	if err != nil {
		return nil, err
	}
	closed := false
	if st.Hours.Exceptions != nil {
		for _, e := range *st.Hours.Exceptions {
			if e.Date == out.Today && e.Closed != nil && *e.Closed {
				closed = true
			}
		}
	}
	courses, err := q.MemDashCourses(ctx, int16(today.Weekday()))
	if err != nil {
		return nil, err
	}
	counts, err := q.MemDashCounts(ctx, day)
	if err != nil {
		return nil, err
	}
	cnt := map[string][2]int{}
	for _, c := range counts {
		cnt[c.CourseID] = [2]int{int(c.Booked), int(c.Waitlist)}
	}
	ovs, err := q.MemDashOverrides(ctx, day)
	if err != nil {
		return nil, err
	}
	over := map[string]int{}
	for _, o := range ovs {
		over[o.CourseID] = int(o.Spots)
	}
	out.TodayBookings = emptyLike(out.TodayBookings)
	for _, c := range courses {
		var row *struct {
			Booked   int    `json:"booked"`
			Closed   bool   `json:"closed"`
			CourseId string `json:"courseId"`
			Spots    int    `json:"spots"`
			Start    string `json:"start"`
			Title    string `json:"title"`
			Trainer  string `json:"trainer"`
			Waitlist int    `json:"waitlist"`
		}
		out.TodayBookings, row = appendZero(out.TodayBookings)
		spots, ok := over[c.ID]
		if !ok {
			spots = int(c.Spots)
		}
		row.Booked, row.Waitlist, row.Closed, row.Spots = cnt[c.ID][0], cnt[c.ID][1], closed, spots
		row.CourseId, row.Start, row.Title, row.Trainer = c.ID, clockStr(c.StartTime), c.Title, c.Trainer
	}

	aps, err := q.MemDashOpenAppointments(ctx)
	if err != nil {
		return nil, err
	}
	out.OpenAppointments = make([]apigen.Appointment, 0, len(aps))
	for _, a := range aps {
		out.OpenAppointments = append(out.OpenAppointments, toAPIAppointment(a, true))
	}
	// Shop-Anfragen nur mit Zusatzrecht „shop“ (wie GET /api/admin/orders).
	out.NewOrders = emptyLike(out.NewOrders)
	if hasPerm(adm, permShop) {
		ords, err := q.MemDashNewOrders(ctx)
		if err != nil {
			return nil, err
		}
		if out.NewOrders, err = memberOrdersToAPI(ctx, q, ords, true); err != nil {
			return nil, err
		}
	}
	due, err := q.MemDashMeasurementsDue(ctx, pgDate(today.AddDate(0, 0, 7)))
	if err != nil {
		return nil, err
	}
	out.MeasurementsDue = emptyLike(out.MeasurementsDue)
	for _, d := range due { // von der Abfrage nach Fälligkeit und Name sortiert
		var row *struct {
			Due      string `json:"due"`
			MemberId string `json:"memberId"`
			Name     string `json:"name"`
		}
		out.MeasurementsDue, row = appendZero(out.MeasurementsDue)
		row.Due, row.MemberId, row.Name = dateStr(d.NextMeasurementDue), d.ID, d.Name
	}
	return apigen.GetAdminDashboard200JSONResponse(out), nil
}
