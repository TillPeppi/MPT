package httpapi

// GET /api/member/me: alles, was der angemeldete Kunde über sich sieht (Regeln wie mock-backend.ts: me).
// Arbeitet nur mit m.ID aus der Sitzung. Interne Felder (Notizblock, Check-up-Interna, adminNote, internalNote)
// gehören nicht in diese Antwort.

import (
	"context"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

// memberNewsItem: News aus Kundensicht (ohne Liste der gemeinten Mitglieder-IDs).
func (s *Server) memberNewsItem(n store.News) apigen.NewsItem {
	out := apigen.NewsItem{
		Id: n.ID, Title: n.Title, Text: n.Text, Audience: apigen.NewsAudience(n.Audience),
		PublishAt: n.PublishAt.Time.In(s.loc).Format("2006-01-02T15:04"),
	}
	if n.Image != "" {
		out.Image = ptr(n.Image)
	}
	if n.Link != "" {
		out.Link = ptr(n.Link)
	}
	if n.Audience == "group" {
		out.Groups = ptr(memberStrs(n.Groups))
	}
	return out
}

// GetMemberMe: GET /api/member/me
func (h *handlers) GetMemberMe(ctx context.Context, _ apigen.GetMemberMeRequestObject) (apigen.GetMemberMeResponseObject, error) {
	s := h.s
	m, err := s.requireMember(ctx)
	if err != nil {
		return nil, err
	}
	q := s.q
	now := s.now()
	today := s.today()
	st, err := s.loadSettings(ctx, q)
	if err != nil {
		return nil, err
	}

	out := apigen.MemberMe{Member: s.memberProfile(m), CheckupPoints: &st.Checkup.Points}
	if st.Checkup.Points == nil {
		out.CheckupPoints = &[]apigen.CheckupPoint{}
	}

	bks, err := q.MemListBookingsSince(ctx, store.MemListBookingsSinceParams{MemberID: m.ID, Since: pgDate(today.AddDate(0, 0, -60))})
	if err != nil {
		return nil, err
	}
	out.Bookings = memberBookingsToAPI(bks)
	if out.Appointments, err = memberAppointments(ctx, q, m.ID, false); err != nil {
		return nil, err
	}
	if out.Orders, err = memberOrders(ctx, q, m.ID, false); err != nil {
		return nil, err
	}
	if out.Plans, err = memberPlans(ctx, q, m.ID); err != nil {
		return nil, err
	}
	if out.Measurements, err = memberMeasurements(ctx, q, m.ID, false); err != nil {
		return nil, err
	}
	if out.Recap, err = s.memberRecapState(ctx, q, m.ID, st); err != nil {
		return nil, err
	}
	days, err := s.memberSessionDays(ctx, q, m.ID, today.AddDate(0, 0, -30), today)
	if err != nil {
		return nil, err
	}
	out.AttendedCount30d = len(days)

	news, err := q.MemListNews(ctx, store.MemListNewsParams{Now: pgTS(now), Groups: memberStrs(m.Groups), MemberID: m.ID})
	if err != nil {
		return nil, err
	}
	out.News = make([]apigen.NewsItem, 0, len(news))
	for _, n := range news {
		out.News = append(out.News, s.memberNewsItem(n))
	}

	// Check-ups aus Kundensicht: nur auffällige Punkte und die Kunden-Notiz
	cus, err := q.MemListCheckups(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	order := map[string]int{}
	for i, p := range st.Checkup.Points {
		order[p.Id] = i
	}
	list := make([]apigen.MemberCheckup, 0, len(cus))
	for _, c := range cus {
		list = append(list, memberCheckupCustomer(c, order))
	}
	out.Checkups = &list
	return apigen.GetMemberMe200JSONResponse(out), nil
}
