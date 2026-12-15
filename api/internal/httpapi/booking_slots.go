package httpapi

import (
	"context"
	"time"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

// GetSlots: GET /api/slots. Öffentlich (nur Zähler, keine Namen). Mit Kunden-Sitzung zusätzlich `mine` und `allowed` je Termin.
func (h *handlers) GetSlots(ctx context.Context, req apigen.GetSlotsRequestObject) (apigen.GetSlotsResponseObject, error) {
	member, err := h.s.memberSession(ctx)
	if err != nil {
		return nil, err
	}
	st, err := h.s.loadSettings(ctx, nil)
	if err != nil {
		return nil, err
	}
	cfg := bookingConfig(st)

	today := h.s.today()
	d0 := today
	if req.Params.From != nil {
		if d0, err = parseDate(*req.Params.From, "Startdatum"); err != nil {
			return nil, err
		}
	}
	n := 14
	if req.Params.Days != nil && *req.Params.Days != 0 {
		n = min(max(*req.Params.Days, 1), 70)
	}
	dEnd := d0.AddDate(0, 0, n-1)
	limit := today.AddDate(0, 0, cfg.weeksAhead*7)

	courses, err := h.s.q.BkListCourses(ctx)
	if err != nil {
		return nil, err
	}
	rng := store.BkSlotCountsParams{FromDate: pgDate(d0), ToDate: pgDate(dEnd)}
	rows, err := h.s.q.BkSlotCounts(ctx, rng)
	if err != nil {
		return nil, err
	}
	overrides, err := h.s.q.BkListOverrides(ctx, store.BkListOverridesParams(rng))
	if err != nil {
		return nil, err
	}
	type counts struct{ booked, waitlist int }
	cnt := map[string]*counts{}
	for _, r := range rows {
		k := bookingSlotKey(r.CourseID, r.Date)
		c := cnt[k]
		if c == nil {
			c = &counts{}
			cnt[k] = c
		}
		switch r.Status {
		case "booked":
			c.booked = int(r.N)
		case "waitlist":
			c.waitlist = int(r.N)
		}
	}
	spotsOverride := map[string]int{}
	for _, o := range overrides {
		spotsOverride[bookingSlotKey(o.CourseID, o.Date)] = int(o.Spots)
	}
	mine := map[string]string{}
	if member != nil {
		own, err := h.s.q.BkMemberBookingsRange(ctx, store.BkMemberBookingsRangeParams{MemberID: &member.ID, FromDate: rng.FromDate, ToDate: rng.ToDate})
		if err != nil {
			return nil, err
		}
		for _, b := range own {
			mine[bookingSlotKey(b.CourseID, b.Date)] = b.Status
		}
	}

	now := h.s.now()
	out := make([]apigen.Slot, 0, len(courses)*2)
	for i := 0; i < n; i++ {
		d := d0.AddDate(0, 0, i)
		date := d.Format(time.DateOnly)
		pd := pgDate(d)
		for _, c := range courses {
			if int(c.Day) != int(d.Weekday()) {
				continue
			}
			k := bookingSlotKey(c.ID, pd)
			spots := int(c.Spots)
			if v, ok := spotsOverride[k]; ok {
				spots = v
			}
			var booked, waitlist int
			if c2 := cnt[k]; c2 != nil {
				booked, waitlist = c2.booked, c2.waitlist
			}
			past := !h.s.studioDateTime(pd, c.StartTime).After(now)
			closed := bookingIsClosed(st, date)
			allowed := bookingAllowed(c, member)
			sl := apigen.Slot{
				CourseId: c.ID, Date: date, Start: clockStr(c.StartTime), Spots: spots, Booked: booked, Waitlist: waitlist,
				Past: past, Closed: closed, Bookable: !past && !closed && !d.After(limit) && allowed,
				Restricted: bookingRestricted(c), Allowed: allowed,
			}
			if s, ok := mine[k]; ok && (s == "booked" || s == "waitlist") {
				sl.Mine = ptr(apigen.SlotMine(s))
			}
			out = append(out, sl)
		}
	}
	return apigen.GetSlots200JSONResponse{Slots: out}, nil
}
