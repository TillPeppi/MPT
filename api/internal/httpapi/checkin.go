package httpapi

// Check-in/Auschecken im Studio und die Regel „Kunden tragen erst nach dem Auschecken ein“.
//
// Ablauf Phase 1 (Konzept 05.12.2026): Kunde hält das Handy an den NFC-Tag (oder scannt den QR-Code) der Station →
// App/Website schickt das Token der Station → eingecheckt. Während des Trainings ist das Eintragen gesperrt
// (Schalter settings.training.allowLogDuringSession, Standard aus). Nach dem Auschecken trägt der Kunde selbst ein.
// Trainer tragen über den Admin jederzeit ein. Vergessenes Auschecken: nach autoCheckoutHours gilt der Check-in
// als beendet (Ende = Beginn + Höchstdauer).
//
// Die Sperre prüft der Server, nicht die App: Website-Zwilling und direkte API-Aufrufe unterliegen denselben Regeln,
// und der Schalter wirkt sofort ohne App-Update.

import (
	"context"
	"time"

	"mpt/api/internal/apigen"
	"mpt/api/internal/auth"
	"mpt/api/internal/store"
)

const (
	defaultAutoCheckoutHours = 3
	maxAutoCheckoutHours     = 12
)

var (
	errCheckinCode    = Fail(400, "Dieser Code ist nicht gültig. Bitte nutze den Check-in im Studio.")
	errCheckinTooMany = Fail(429, "Zu viele Versuche. Bitte warte ein paar Minuten.")
)

// autoCheckoutHours aus den Einstellungen (1–12, Standard 3).
func autoCheckoutHours(st apigen.SiteSettings) int {
	h := defaultAutoCheckoutHours
	if st.Training != nil && st.Training.AutoCheckoutHours != nil {
		h = int(*st.Training.AutoCheckoutHours)
	}
	return min(max(h, 1), maxAutoCheckoutHours)
}

// checkinExpired: offener Check-in ist älter als die Höchstdauer (alle Check-in-Zeitpunkte kommen von s.now()).
func checkinExpired(c store.Checkin, hours int, now time.Time) bool {
	return c.CheckedInAt.Time.Add(time.Duration(hours) * time.Hour).Before(now)
}

// openCheckin: aktueller offener Check-in (nil = keiner). In einer Transaktion (lock=true) wird er gesperrt und ein
// abgelaufener sofort geschlossen.
func (s *Server) openCheckin(ctx context.Context, q *store.Queries, memberID string, hours int, lock bool) (*store.Checkin, error) {
	var c store.Checkin
	var err error
	if lock {
		c, err = q.CkOpenCheckin(ctx, memberID)
	} else {
		c, err = q.CkOpenCheckinRead(ctx, memberID)
	}
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if checkinExpired(c, hours, s.now()) {
		if lock {
			if err := q.CkAutoClose(ctx, store.CkAutoCloseParams{ID: c.ID, Hours: int32(hours)}); err != nil {
				return nil, err
			}
		}
		return nil, nil
	}
	return &c, nil
}

// checkinStatus: Status für die Anzeige und die Sperre beim Eintragen.
func checkinStatus(m store.Member, open *store.Checkin, st apigen.SiteSettings) apigen.CheckinStatus {
	out := apigen.CheckinStatus{CanLog: true}
	if open != nil {
		out.CheckedIn = true
		out.Since = ptr(tsStr(open.CheckedInAt))
	}
	allowDuring := st.Training != nil && st.Training.AllowLogDuringSession != nil && *st.Training.AllowLogDuringSession
	switch {
	case !m.SelfTracking:
		out.CanLog, out.Reason = false, ptr("Dein Training trägt dein Trainer ein.")
	case open != nil && !allowDuring:
		out.CanLog, out.Reason = false, ptr("Eintragen ist nach dem Auschecken möglich.")
	}
	return out
}

// memberCheckinState lädt Einstellungen und offenen Check-in (in einer Transaktion gesperrt).
func (s *Server) memberCheckinState(ctx context.Context, q *store.Queries, m store.Member, lock bool) (apigen.CheckinStatus, *store.Checkin, apigen.SiteSettings, error) {
	st, err := s.loadSettings(ctx, q)
	if err != nil {
		return apigen.CheckinStatus{}, nil, st, err
	}
	open, err := s.openCheckin(ctx, q, m.ID, autoCheckoutHours(st), lock)
	if err != nil {
		return apigen.CheckinStatus{}, nil, st, err
	}
	return checkinStatus(m, open, st), open, st, nil
}

// requireMemberCanLog: Sperre für Kunden-Einträge (innerhalb der Transaktion, Kunde ist gesperrt).
func (s *Server) requireMemberCanLog(ctx context.Context, q *store.Queries, m store.Member) error {
	status, _, _, err := s.memberCheckinState(ctx, q, m, true)
	if err != nil {
		return err
	}
	if !status.CanLog {
		return Fail(403, *status.Reason)
	}
	return nil
}

func checkinResp(st apigen.CheckinStatus) apigen.CheckinStatusJSONResponse {
	return apigen.CheckinStatusJSONResponse(st)
}

// ---------------------------------------------------------------- Kunde

// GetMemberCheckin: GET /api/member/checkin
func (h *handlers) GetMemberCheckin(ctx context.Context, _ apigen.GetMemberCheckinRequestObject) (apigen.GetMemberCheckinResponseObject, error) {
	m, err := h.s.requireMember(ctx)
	if err != nil {
		return nil, err
	}
	st, _, _, err := h.s.memberCheckinState(ctx, h.s.q, m, false)
	if err != nil {
		return nil, err
	}
	return apigen.GetMemberCheckin200JSONResponse{CheckinStatusJSONResponse: checkinResp(st)}, nil
}

// MemberCheckin: POST /api/member/checkin — Token der Station prüfen, dann einchecken (idempotent).
func (h *handlers) MemberCheckin(ctx context.Context, req apigen.MemberCheckinRequestObject) (apigen.MemberCheckinResponseObject, error) {
	s := h.s
	m, err := s.requireMember(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	key := "checkin:" + m.ID
	if !s.checkinLimit.Allow(key) {
		return nil, errCheckinTooMany
	}
	tok := req.Body.Token
	if !auth.PlausibleToken(tok) {
		return nil, errCheckinCode
	}
	station, err := s.q.CkStationByHash(ctx, auth.HashToken(tok))
	if isNoRows(err) {
		return nil, errCheckinCode
	}
	if err != nil {
		return nil, err
	}
	s.checkinLimit.Undo(key)
	var status apigen.CheckinStatus
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		mm, err := q.MemLockMember(ctx, m.ID)
		if err != nil {
			return err
		}
		_, open, st, err := s.memberCheckinState(ctx, q, mm, true)
		if err != nil {
			return err
		}
		if open == nil {
			c, err := q.CkInsertCheckin(ctx, store.CkInsertCheckinParams{MemberID: mm.ID, StationID: &station.ID, Source: "station", At: pgTS(s.now())})
			if err != nil {
				return err
			}
			open = &c
			if err := q.CkTouchStation(ctx, station.ID); err != nil {
				return err
			}
			if err := s.audit(ctx, q, memberActor(mm), "checkin.in", "member", mm.ID, map[string]any{"stationId": station.ID}); err != nil {
				return err
			}
		}
		status = checkinStatus(mm, open, st)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return apigen.MemberCheckin200JSONResponse{CheckinStatusJSONResponse: checkinResp(status)}, nil
}

// MemberCheckout: POST /api/member/checkout (idempotent).
func (h *handlers) MemberCheckout(ctx context.Context, _ apigen.MemberCheckoutRequestObject) (apigen.MemberCheckoutResponseObject, error) {
	s := h.s
	m, err := s.requireMember(ctx)
	if err != nil {
		return nil, err
	}
	var status apigen.CheckinStatus
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		mm, err := q.MemLockMember(ctx, m.ID)
		if err != nil {
			return err
		}
		_, open, st, err := s.memberCheckinState(ctx, q, mm, true)
		if err != nil {
			return err
		}
		if open != nil {
			if err := q.CkCheckout(ctx, store.CkCheckoutParams{ID: open.ID, OutSource: "member", At: pgTS(s.now())}); err != nil {
				return err
			}
			if err := s.audit(ctx, q, memberActor(mm), "checkin.out", "member", mm.ID, nil); err != nil {
				return err
			}
		}
		status = checkinStatus(mm, nil, st)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return apigen.MemberCheckout200JSONResponse{CheckinStatusJSONResponse: checkinResp(status)}, nil
}

// ---------------------------------------------------------------- Admin

// ListCheckins: GET /api/admin/checkins?date=YYYY-MM-DD (Standard heute, Studio-Zeit).
func (h *handlers) ListCheckins(ctx context.Context, req apigen.ListCheckinsRequestObject) (apigen.ListCheckinsResponseObject, error) {
	s := h.s
	if _, err := s.requireAdmin(ctx, permStaff); err != nil {
		return nil, err
	}
	day := s.today()
	if req.Params.Date != nil {
		d, err := parseDate(*req.Params.Date, "Datum")
		if err != nil {
			return nil, err
		}
		day = d
	}
	from := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, s.loc)
	rows, err := s.q.CkListDay(ctx, store.CkListDayParams{FromTs: pgTS(from), ToTs: pgTS(from.AddDate(0, 0, 1))})
	if err != nil {
		return nil, err
	}
	st, err := s.loadSettings(ctx, nil)
	if err != nil {
		return nil, err
	}
	hours := autoCheckoutHours(st)
	out := make([]apigen.AdminCheckin, 0, len(rows))
	for _, r := range rows {
		c := apigen.AdminCheckin{
			Id: r.ID, MemberId: r.MemberID, MemberName: r.MemberName, CheckedInAt: tsStr(r.CheckedInAt),
			Source: apigen.AdminCheckinSource(r.Source), Station: r.StationName,
		}
		switch {
		case r.CheckedOutAt.Valid:
			c.CheckedOutAt = ptr(tsStr(r.CheckedOutAt))
			c.OutSource = (*apigen.AdminCheckinOutSource)(r.OutSource)
		case checkinExpired(store.Checkin{CheckedInAt: r.CheckedInAt}, hours, s.now()):
			// noch nicht vom Job geschlossen: so anzeigen, wie er geschlossen wird
			c.CheckedOutAt = ptr(isoTime(r.CheckedInAt.Time.Add(time.Duration(hours) * time.Hour)))
			auto := apigen.AdminCheckinOutSource("auto")
			c.OutSource = &auto
		}
		out = append(out, c)
	}
	return apigen.ListCheckins200JSONResponse{Checkins: out}, nil
}

// AdminCheckin: POST /api/admin/checkins — Kunden von Hand ein- oder auschecken.
func (h *handlers) AdminCheckin(ctx context.Context, req apigen.AdminCheckinRequestObject) (apigen.AdminCheckinResponseObject, error) {
	s := h.s
	a, err := s.requireAdmin(ctx, permStaff)
	if err != nil {
		return nil, err
	}
	if req.Body == nil || (req.Body.Action != "in" && req.Body.Action != "out") {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		m, err := q.MemLockMember(ctx, req.Body.MemberId)
		if isNoRows(err) {
			return errMemberNotFound
		}
		if err != nil {
			return err
		}
		_, open, _, err := s.memberCheckinState(ctx, q, m, true)
		if err != nil {
			return err
		}
		switch {
		case req.Body.Action == "in" && open == nil:
			if !m.Active {
				return Fail(400, "Der Kunde ist inaktiv.")
			}
			if _, err := q.CkInsertCheckin(ctx, store.CkInsertCheckinParams{MemberID: m.ID, Source: "staff", At: pgTS(s.now())}); err != nil {
				return err
			}
		case req.Body.Action == "out" && open != nil:
			if err := q.CkCheckout(ctx, store.CkCheckoutParams{ID: open.ID, OutSource: "staff", At: pgTS(s.now())}); err != nil {
				return err
			}
		default:
			return nil // schon im gewünschten Zustand
		}
		return s.audit(ctx, q, adminActor(a), "checkin."+string(req.Body.Action), "member", m.ID, map[string]any{"byStaff": true})
	})
	if err != nil {
		return nil, err
	}
	return apigen.AdminCheckin200JSONResponse{OkJSONResponse: apigen.OkJSONResponse(ok())}, nil
}

// ---------------------------------------------------------------- Stationen (nur Chef)

func toAPIStation(st store.CheckinStation) apigen.CheckinStation {
	var last *string
	if st.LastUsedAt.Valid {
		last = ptr(tsStr(st.LastUsedAt))
	}
	return apigen.CheckinStation{Id: st.ID, Name: st.Name, Active: st.Active, CreatedAt: tsStr(st.CreatedAt), LastUsedAt: last}
}

func stationName(v string) (string, error) {
	n := cleanText(v, 80)
	if n == "" {
		return "", Fail(400, "Bitte gib der Station einen Namen.")
	}
	return n, nil
}

// ListCheckinStations: GET /api/admin/checkin-stations
func (h *handlers) ListCheckinStations(ctx context.Context, _ apigen.ListCheckinStationsRequestObject) (apigen.ListCheckinStationsResponseObject, error) {
	if _, err := h.s.requireAdmin(ctx, permOwner); err != nil {
		return nil, err
	}
	rows, err := h.s.q.CkListStations(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]apigen.CheckinStation, 0, len(rows))
	for _, r := range rows {
		out = append(out, toAPIStation(r))
	}
	return apigen.ListCheckinStations200JSONResponse{Stations: out}, nil
}

// CreateCheckinStation: POST /api/admin/checkin-stations — das Token gibt es nur in dieser Antwort.
func (h *handlers) CreateCheckinStation(ctx context.Context, req apigen.CreateCheckinStationRequestObject) (apigen.CreateCheckinStationResponseObject, error) {
	s := h.s
	a, err := s.requireAdmin(ctx, permOwner)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	name, err := stationName(req.Body.Name)
	if err != nil {
		return nil, err
	}
	tok, hash, err := auth.NewToken()
	if err != nil {
		return nil, err
	}
	var st store.CheckinStation
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if st, err = q.CkInsertStation(ctx, store.CkInsertStationParams{Name: name, TokenHash: hash}); err != nil {
			return err
		}
		return s.audit(ctx, q, adminActor(a), "station.create", "checkin_station", st.ID, map[string]any{"name": name})
	})
	if err != nil {
		return nil, err
	}
	return apigen.CreateCheckinStation201JSONResponse{CheckinStationWithTokenJSONResponse: apigen.CheckinStationWithTokenJSONResponse{
		Station: toAPIStation(st), Token: &tok,
	}}, nil
}

// UpdateCheckinStation: POST /api/admin/checkin-stations/{id}
func (h *handlers) UpdateCheckinStation(ctx context.Context, req apigen.UpdateCheckinStationRequestObject) (apigen.UpdateCheckinStationResponseObject, error) {
	s := h.s
	a, err := s.requireAdmin(ctx, permOwner)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	var st store.CheckinStation
	var newTok *string
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		cur, err := q.CkGetStation(ctx, req.Id)
		if isNoRows(err) {
			return Fail(404, "Station nicht gefunden.")
		}
		if err != nil {
			return err
		}
		name, active, hash := cur.Name, cur.Active, cur.TokenHash
		fields := []string{}
		if req.Body.Name != nil {
			if name, err = stationName(*req.Body.Name); err != nil {
				return err
			}
			fields = append(fields, "name")
		}
		if req.Body.Active != nil {
			active = *req.Body.Active
			fields = append(fields, "active")
		}
		if req.Body.RotateToken != nil && *req.Body.RotateToken {
			tok, h, err := auth.NewToken()
			if err != nil {
				return err
			}
			hash, newTok = h, &tok
			fields = append(fields, "token")
		}
		if st, err = q.CkUpdateStation(ctx, store.CkUpdateStationParams{ID: cur.ID, Name: name, Active: active, TokenHash: hash}); err != nil {
			return err
		}
		return s.audit(ctx, q, adminActor(a), "station.update", "checkin_station", cur.ID, map[string]any{"fields": fields})
	})
	if err != nil {
		return nil, err
	}
	return apigen.UpdateCheckinStation200JSONResponse{CheckinStationWithTokenJSONResponse: apigen.CheckinStationWithTokenJSONResponse{
		Station: toAPIStation(st), Token: newTok,
	}}, nil
}

// CloseStaleCheckins schließt vergessene Check-ins (Hintergrundjob, stündlich). Höchstdauer aus den Einstellungen.
func CloseStaleCheckins(ctx context.Context, q *store.Queries, now time.Time) error {
	st, err := (&Server{}).loadSettings(ctx, q)
	if err != nil {
		return err
	}
	_, err = q.CkCloseStale(ctx, store.CkCloseStaleParams{Hours: int32(autoCheckoutHours(st)), Now: pgTS(now)})
	return err
}
