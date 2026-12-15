package httpapi

// Unterressourcen einer Kunden-Akte anlegen, ändern und löschen: Pläne, Trainingslogs, Messungen, Check-ups.
// Jede Änderung läuft in einer Transaktion unter Sperre der Kunden-Zeile und steht im Protokoll (nur Metadaten).

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgtype"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

func memberNullable(id string) *string {
	if id == "" {
		return nil
	}
	return &id
}

func memberNumeric(f *float64) pgtype.Numeric {
	if f == nil {
		return pgtype.Numeric{}
	}
	return pgNum(*f)
}

// SaveMemberItem: POST /api/admin/members/{id}/{resource} — ohne `id` im Body anlegen, mit `id` ändern.
func (h *handlers) SaveMemberItem(ctx context.Context, req apigen.SaveMemberItemRequestObject) (apigen.SaveMemberItemResponseObject, error) {
	s := h.s
	a, err := s.requireAdmin(ctx, permStaff)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	raw := map[string]any(*req.Body)
	if raw == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	switch req.Resource {
	case apigen.Plans, apigen.Logs, apigen.Measurements, apigen.Checkups:
	default:
		return nil, Fail(404, "Unbekannte Ressource.")
	}
	itemID := rawString(raw["id"])
	var savedID string
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if _, err := q.MemLockMember(ctx, req.Id); isNoRows(err) {
			return errMemberNotFound
		} else if err != nil {
			return err
		}
		st, err := s.loadSettings(ctx, q)
		if err != nil {
			return err
		}
		switch req.Resource {
		case apigen.Plans:
			savedID, err = s.memberSavePlan(ctx, q, req.Id, itemID, raw)
		case apigen.Logs:
			savedID, err = s.memberSaveLog(ctx, q, req.Id, itemID, raw)
		case apigen.Measurements:
			savedID, err = s.memberSaveMeasurement(ctx, q, st, req.Id, itemID, raw)
		default:
			savedID, err = s.memberSaveCheckup(ctx, q, st, req.Id, itemID, raw)
		}
		if err != nil {
			return err
		}
		action := "member.item.create"
		if itemID != "" {
			action = "member.item.update"
		}
		return s.audit(ctx, q, adminActor(a), action, "member", req.Id, map[string]any{"resource": string(req.Resource), "itemId": savedID})
	})
	if err != nil {
		return nil, err
	}
	return apigen.SaveMemberItem201JSONResponse{IdResultJSONResponse: apigen.IdResultJSONResponse{Id: savedID}}, nil
}

func (s *Server) memberSavePlan(ctx context.Context, q *store.Queries, memberID, itemID string, raw map[string]any) (string, error) {
	if itemID != "" {
		if _, err := q.MemGetPlan(ctx, store.MemGetPlanParams{ID: itemID, MemberID: memberID}); isNoRows(err) {
			return "", Fail(404, "Plan nicht gefunden.")
		} else if err != nil {
			return "", err
		}
	}
	p, err := parsePlan(raw)
	if err != nil {
		return "", err
	}
	if itemID == "" {
		return q.MemInsertPlan(ctx, store.MemInsertPlanParams{
			MemberID: memberID, Title: p.Title, Status: p.Status, StartDate: pgDate(p.Start), EndDate: memberDateVal(p.End),
			Goal: p.Goal, Note: p.Note, Days: p.DaysJSON,
		})
	}
	return itemID, q.MemUpdatePlan(ctx, store.MemUpdatePlanParams{
		ID: itemID, MemberID: memberID, Title: p.Title, Status: p.Status, StartDate: pgDate(p.Start), EndDate: memberDateVal(p.End),
		Goal: p.Goal, Note: p.Note, Days: p.DaysJSON,
	})
}

func (s *Server) memberSaveLog(ctx context.Context, q *store.Queries, memberID, itemID string, raw map[string]any) (string, error) {
	plan, err := q.MemGetPlan(ctx, store.MemGetPlanParams{ID: rawString(raw["planId"]), MemberID: memberID})
	if isNoRows(err) {
		return "", Fail(404, "Plan nicht gefunden.")
	}
	if err != nil {
		return "", err
	}
	if itemID != "" {
		if _, err := q.MemGetLog(ctx, store.MemGetLogParams{ID: itemID, PlanID: plan.ID}); isNoRows(err) {
			return "", Fail(404, "Eintrag nicht gefunden.")
		} else if err != nil {
			return "", err
		}
	}
	var days []apigen.PlanDay
	if err := json.Unmarshal(plan.Days, &days); err != nil {
		return "", err
	}
	l, err := parseLog(days, raw)
	if err != nil {
		return "", err
	}
	if itemID == "" {
		itemID, err = q.MemInsertLog(ctx, store.MemInsertLogParams{PlanID: plan.ID, DayID: l.DayID, Date: pgDate(l.Date), Note: l.Note})
	} else {
		if err = q.MemUpdateLog(ctx, store.MemUpdateLogParams{ID: itemID, DayID: l.DayID, Date: pgDate(l.Date), Note: l.Note}); err == nil {
			err = q.MemDeleteLogSets(ctx, itemID)
		}
	}
	if err != nil {
		return "", err
	}
	if len(l.Sets) > 0 {
		b, err := json.Marshal(l.Sets)
		if err != nil {
			return "", err
		}
		if err := q.MemInsertLogSets(ctx, store.MemInsertLogSetsParams{LogID: itemID, Sets: b}); err != nil {
			return "", err
		}
	}
	return itemID, nil
}

func (s *Server) memberSaveMeasurement(ctx context.Context, q *store.Queries, st apigen.SiteSettings, memberID, itemID string, raw map[string]any) (string, error) {
	if itemID != "" {
		if _, err := q.MemGetMeasurement(ctx, store.MemGetMeasurementParams{ID: itemID, MemberID: memberID}); isNoRows(err) {
			return "", Fail(404, "Messung nicht gefunden.")
		} else if err != nil {
			return "", err
		}
	}
	m, err := parseMeasurement(st, raw)
	if err != nil {
		return "", err
	}
	if itemID == "" {
		return q.MemInsertMeasurement(ctx, store.MemInsertMeasurementParams{
			MemberID: memberID, Date: pgDate(m.Date), Weight: memberNumeric(m.Weight), LeanMass: memberNumeric(m.LeanMass),
			Bodyfat: memberNumeric(m.Fat), Skinfolds: m.Skinfolds, Girths: m.Girths, Note: m.Note,
		})
	}
	return itemID, q.MemUpdateMeasurement(ctx, store.MemUpdateMeasurementParams{
		ID: itemID, MemberID: memberID, Date: pgDate(m.Date), Weight: memberNumeric(m.Weight), LeanMass: memberNumeric(m.LeanMass),
		Bodyfat: memberNumeric(m.Fat), Skinfolds: m.Skinfolds, Girths: m.Girths, Note: m.Note,
	})
}

func (s *Server) memberSaveCheckup(ctx context.Context, q *store.Queries, st apigen.SiteSettings, memberID, itemID string, raw map[string]any) (string, error) {
	if itemID != "" {
		if _, err := q.MemGetCheckup(ctx, store.MemGetCheckupParams{ID: itemID, MemberID: memberID}); isNoRows(err) {
			return "", Fail(404, "Check-up nicht gefunden.")
		} else if err != nil {
			return "", err
		}
	}
	c, err := parseCheckup(st, raw)
	if err != nil {
		return "", err
	}
	// Verknüpfungen müssen zu dieser Akte gehören
	if c.MeasurementID != "" {
		if _, err := q.MemGetMeasurement(ctx, store.MemGetMeasurementParams{ID: c.MeasurementID, MemberID: memberID}); isNoRows(err) {
			return "", Fail(400, "Die verknüpfte Messung gibt es nicht.")
		} else if err != nil {
			return "", err
		}
	}
	if c.PlanID != "" {
		if _, err := q.MemGetPlan(ctx, store.MemGetPlanParams{ID: c.PlanID, MemberID: memberID}); isNoRows(err) {
			return "", Fail(400, "Der verknüpfte Plan existiert nicht.")
		} else if err != nil {
			return "", err
		}
	}
	screen, err := memberScreenJSON(c.Screen, c.CustomerNote)
	if err != nil {
		return "", err
	}
	if itemID == "" {
		return q.MemInsertCheckup(ctx, store.MemInsertCheckupParams{
			MemberID: memberID, Date: pgDate(c.Date), MeasurementID: memberNullable(c.MeasurementID),
			PlanID: memberNullable(c.PlanID), Screen: screen, Note: c.Note,
		})
	}
	return itemID, q.MemUpdateCheckup(ctx, store.MemUpdateCheckupParams{
		ID: itemID, MemberID: memberID, Date: pgDate(c.Date), MeasurementID: memberNullable(c.MeasurementID),
		PlanID: memberNullable(c.PlanID), Screen: screen, Note: c.Note,
	})
}

// DeleteMemberItem: DELETE /api/admin/members/{id}/{resource}/{itemId} (Logs zusätzlich mit ?plan=…)
func (h *handlers) DeleteMemberItem(ctx context.Context, req apigen.DeleteMemberItemRequestObject) (apigen.DeleteMemberItemResponseObject, error) {
	s := h.s
	a, err := s.requireAdmin(ctx, permStaff)
	if err != nil {
		return nil, err
	}
	switch req.Resource {
	case apigen.Plans, apigen.Logs, apigen.Measurements, apigen.Checkups:
	default:
		return nil, Fail(404, "Unbekannte Ressource.")
	}
	errGone := Fail(404, "Eintrag nicht gefunden.")
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if _, err := q.MemLockMember(ctx, req.Id); isNoRows(err) {
			return errMemberNotFound
		} else if err != nil {
			return err
		}
		var n int64
		var err error
		switch req.Resource {
		case apigen.Plans:
			// Check-ups behalten ihre Daten, nur die Verknüpfung entfällt (ON DELETE SET NULL)
			n, err = q.MemDeletePlan(ctx, store.MemDeletePlanParams{ID: req.ItemId, MemberID: req.Id})
		case apigen.Logs:
			if req.Params.Plan == nil {
				return errGone
			}
			n, err = q.MemDeleteLog(ctx, store.MemDeleteLogParams{ID: req.ItemId, PlanID: *req.Params.Plan, MemberID: req.Id})
		case apigen.Measurements:
			n, err = q.MemDeleteMeasurement(ctx, store.MemDeleteMeasurementParams{ID: req.ItemId, MemberID: req.Id})
		default:
			n, err = q.MemDeleteCheckup(ctx, store.MemDeleteCheckupParams{ID: req.ItemId, MemberID: req.Id})
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return errGone
		}
		return s.audit(ctx, q, adminActor(a), "member.item.delete", "member", req.Id, map[string]any{"resource": string(req.Resource), "itemId": req.ItemId})
	})
	if err != nil {
		return nil, err
	}
	return apigen.DeleteMemberItem200JSONResponse{OkJSONResponse: apigen.OkJSONResponse(ok())}, nil
}
