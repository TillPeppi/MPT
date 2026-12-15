package httpapi

// Kunden-Akten im Admin: Liste, Detail, Anlegen, Ändern (Regeln wie mock-admin-backend.ts).
// Trainer (permStaff) dürfen alles hier; Löschen und DSGVO-Export sind nur dem Chef erlaubt (adminmembers_gdpr.go).

import (
	"context"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

// ListAdminMembers: GET /api/admin/members
func (h *handlers) ListAdminMembers(ctx context.Context, _ apigen.ListAdminMembersRequestObject) (apigen.ListAdminMembersResponseObject, error) {
	s := h.s
	if _, err := s.requireAdmin(ctx, permStaff); err != nil {
		return nil, err
	}
	members, err := s.q.MemListMembers(ctx)
	if err != nil {
		return nil, err
	}
	last, err := s.q.MemLastSessions(ctx, store.MemLastSessionsParams{Today: pgDate(s.today()), Tz: s.loc.String(), Now: pgTS(s.now())})
	if err != nil {
		return nil, err
	}
	lastBy := make(map[string]pgtype.Date, len(last))
	for _, l := range last {
		lastBy[l.MemberID] = l.LastDate
	}
	rows := make([]apigen.AdminMemberRow, 0, len(members))
	for _, m := range members {
		rows = append(rows, apigen.AdminMemberRow{
			Id: m.ID, Name: m.Name, Email: m.Email, Phone: m.Phone, Active: m.Active, Tariff: m.Tariff,
			Groups: memberStrs(m.Groups), NextMeasurementDue: datePtr(m.NextMeasurementDue),
			HasPassword: m.PasswordHash != nil, TrialEnd: datePtr(m.TrialEnd), LastSession: datePtr(lastBy[m.ID]),
		})
	}
	// Deutsche Sortierung nach Name (Groß-/Kleinschreibung egal); die Abfrage sortiert schon grob vor.
	sortMemberRows(rows)
	return apigen.ListAdminMembers200JSONResponse{Members: rows}, nil
}

func sortMemberRows(rows []apigen.AdminMemberRow) {
	key := func(s string) string {
		return strings.NewReplacer("ä", "a", "ö", "o", "ü", "u", "ß", "ss").Replace(strings.ToLower(s))
	}
	sort.SliceStable(rows, func(i, j int) bool { return key(rows[i].Name) < key(rows[j].Name) })
}

// GetAdminMember: GET /api/admin/members/{id}
func (h *handlers) GetAdminMember(ctx context.Context, req apigen.GetAdminMemberRequestObject) (apigen.GetAdminMemberResponseObject, error) {
	s := h.s
	if _, err := s.requireAdmin(ctx, permStaff); err != nil {
		return nil, err
	}
	q := s.q
	m, err := q.MemGetMember(ctx, req.Id)
	if isNoRows(err) {
		return nil, errMemberNotFound
	}
	if err != nil {
		return nil, err
	}
	out := apigen.AdminMemberDetail{Member: s.memberAdminView(m)}
	if out.Plans, err = memberPlans(ctx, q, m.ID); err != nil {
		return nil, err
	}
	if out.Measurements, err = memberMeasurements(ctx, q, m.ID, true); err != nil {
		return nil, err
	}
	cus, err := q.MemListCheckups(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	out.Checkups = make([]apigen.CheckUp, 0, len(cus))
	for _, c := range cus {
		out.Checkups = append(out.Checkups, memberCheckupAdmin(c))
	}
	bks, err := q.MemListBookingsAll(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	out.Bookings = memberBookingsToAPI(bks)
	if out.Appointments, err = memberAppointments(ctx, q, m.ID, true); err != nil {
		return nil, err
	}
	if out.Orders, err = memberOrders(ctx, q, m.ID, true); err != nil {
		return nil, err
	}
	if out.Recaps, err = memberRecaps(ctx, q, m.ID); err != nil {
		return nil, err
	}
	return apigen.GetAdminMember200JSONResponse(out), nil
}

// CreateAdminMember: POST /api/admin/members
func (h *handlers) CreateAdminMember(ctx context.Context, req apigen.CreateAdminMemberRequestObject) (apigen.CreateAdminMemberResponseObject, error) {
	s := h.s
	a, err := s.requireAdmin(ctx, permStaff)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	p := memberPresenceFrom(ctx)
	if !p.has("name", req.Body.Name != nil) || !p.has("email", req.Body.Email != nil) {
		return nil, Fail(400, "Name und E-Mail sind Pflichtfelder.")
	}
	d := memberDraft{Tariff: "kleingruppe", Active: true, Groups: []string{}}
	fields, err := memberApply(&d, *req.Body, p)
	if err != nil {
		return nil, err
	}
	var id string
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		var err error
		id, err = q.MemInsertMember(ctx, store.MemInsertMemberParams{
			Email: d.Email, Name: d.Name, Phone: d.Phone, Birthday: memberDateVal(d.Birthday), Goal: d.Goal,
			Active: d.Active, Tariff: d.Tariff, Groups: d.Groups, TrialStart: memberDateVal(d.TrialStart),
			TrialEnd: memberDateVal(d.TrialEnd), NextMeasurementDue: memberDateVal(d.NextDue), Notes: d.Notes,
		})
		if isUniqueViolation(err) {
			return errMemberEmailTaken
		}
		if err != nil {
			return err
		}
		if req.Body.SelfTracking != nil {
			if err := q.MemSetSelfTracking(ctx, store.MemSetSelfTrackingParams{ID: id, SelfTracking: *req.Body.SelfTracking}); err != nil {
				return err
			}
			fields = append(fields, "selfTracking")
		}
		return s.audit(ctx, q, adminActor(a), "member.create", "member", id, map[string]any{"fields": fields})
	})
	if err != nil {
		return nil, err
	}
	return apigen.CreateAdminMember201JSONResponse{IdResultJSONResponse: apigen.IdResultJSONResponse{Id: id}}, nil
}

// UpdateAdminMember: PUT /api/admin/members/{id}
func (h *handlers) UpdateAdminMember(ctx context.Context, req apigen.UpdateAdminMemberRequestObject) (apigen.UpdateAdminMemberResponseObject, error) {
	s := h.s
	a, err := s.requireAdmin(ctx, permStaff)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	p := memberPresenceFrom(ctx)
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		m, err := q.MemLockMember(ctx, req.Id)
		if isNoRows(err) {
			return errMemberNotFound
		}
		if err != nil {
			return err
		}
		d := memberDraftOf(m)
		fields, err := memberApply(&d, *req.Body, p)
		if err != nil {
			return err
		}
		err = q.MemUpdateMember(ctx, store.MemUpdateMemberParams{
			ID: m.ID, Email: d.Email, Name: d.Name, Phone: d.Phone, Birthday: memberDateVal(d.Birthday), Goal: d.Goal,
			Active: d.Active, Tariff: d.Tariff, Groups: d.Groups, TrialStart: memberDateVal(d.TrialStart),
			TrialEnd: memberDateVal(d.TrialEnd), NextMeasurementDue: memberDateVal(d.NextDue), Notes: d.Notes,
		})
		if isUniqueViolation(err) {
			return errMemberEmailTaken
		}
		if err != nil {
			return err
		}
		if !d.Active {
			// Deaktivierter Kunde wird überall abgemeldet
			if err := q.MemDeleteSessions(ctx, m.ID); err != nil {
				return err
			}
		}
		if req.Body.SelfTracking != nil {
			if err := q.MemSetSelfTracking(ctx, store.MemSetSelfTrackingParams{ID: m.ID, SelfTracking: *req.Body.SelfTracking}); err != nil {
				return err
			}
			fields = append(fields, "selfTracking")
		}
		return s.audit(ctx, q, adminActor(a), "member.update", "member", m.ID, map[string]any{"fields": fields})
	})
	if err != nil {
		return nil, err
	}
	return apigen.UpdateAdminMember200JSONResponse{OkJSONResponse: apigen.OkJSONResponse(ok())}, nil
}
