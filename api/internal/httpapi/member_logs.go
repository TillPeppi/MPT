package httpapi

// Kunden tragen ihr Training selbst ein (Kundenbereich/App). Regeln:
//   - nur eigene, aktive Pläne; nur Einträge mit entered_by = 'member' sind änderbar/löschbar
//   - gesperrt, solange eingecheckt (außer Schalter) oder wenn Selbst-Eintragen für den Kunden aus ist
//   - Datum: heute bis höchstens memberLogMaxAgeDays zurück, nicht in der Zukunft

import (
	"context"
	"encoding/json"
	"time"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

const memberLogMaxAgeDays = 14

var (
	errLogNotFound   = Fail(404, "Eintrag nicht gefunden.")
	errLogFromCoach  = Fail(403, "Einträge deines Trainers kannst du nicht ändern.")
	errLogDateWindow = Fail(400, "Du kannst Training von heute bis 14 Tage zurück eintragen.")
)

// SaveMemberLog: POST /api/member/logs
func (h *handlers) SaveMemberLog(ctx context.Context, req apigen.SaveMemberLogRequestObject) (apigen.SaveMemberLogResponseObject, error) {
	s := h.s
	m, err := s.requireMember(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	in := *req.Body
	// parseLog arbeitet auf der Rohform (wie die Admin-Route): gleiche Prüfung der Sätze.
	b, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	var savedID string
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		mm, err := q.MemLockMember(ctx, m.ID)
		if err != nil {
			return err
		}
		if err := s.requireMemberCanLog(ctx, q, mm); err != nil {
			return err
		}
		plan, err := q.MemGetPlan(ctx, store.MemGetPlanParams{ID: in.PlanId, MemberID: mm.ID})
		if isNoRows(err) {
			return Fail(404, "Plan nicht gefunden.")
		}
		if err != nil {
			return err
		}
		if plan.Status != "active" {
			return Fail(400, "Dieser Plan ist abgeschlossen.")
		}
		itemID := ""
		if in.Id != nil && *in.Id != "" {
			itemID = *in.Id
			cur, err := q.MemGetLog(ctx, store.MemGetLogParams{ID: itemID, PlanID: plan.ID})
			if isNoRows(err) {
				return errLogNotFound
			}
			if err != nil {
				return err
			}
			if cur.EnteredBy != "member" {
				return errLogFromCoach
			}
			if !s.inLogWindow(cur.Date.Time) {
				return errLogDateWindow
			}
		}
		var days []apigen.PlanDay
		if err := json.Unmarshal(plan.Days, &days); err != nil {
			return err
		}
		l, err := parseLog(days, raw)
		if err != nil {
			return err
		}
		if !s.inLogWindow(l.Date) {
			return errLogDateWindow
		}
		if itemID == "" {
			itemID, err = q.MemInsertMemberLog(ctx, store.MemInsertMemberLogParams{PlanID: plan.ID, DayID: l.DayID, Date: pgDate(l.Date), Note: l.Note})
		} else if err = q.MemUpdateLog(ctx, store.MemUpdateLogParams{ID: itemID, DayID: l.DayID, Date: pgDate(l.Date), Note: l.Note}); err == nil {
			err = q.MemDeleteLogSets(ctx, itemID)
		}
		if err != nil {
			return err
		}
		if len(l.Sets) > 0 {
			sb, err := json.Marshal(l.Sets)
			if err != nil {
				return err
			}
			if err := q.MemInsertLogSets(ctx, store.MemInsertLogSetsParams{LogID: itemID, Sets: sb}); err != nil {
				return err
			}
		}
		action := "member.log.create"
		if in.Id != nil && *in.Id != "" {
			action = "member.log.update"
		}
		savedID = itemID
		return s.audit(ctx, q, memberActor(mm), action, "member", mm.ID, map[string]any{"itemId": itemID, "planId": plan.ID})
	})
	if err != nil {
		return nil, err
	}
	return apigen.SaveMemberLog201JSONResponse{IdResultJSONResponse: apigen.IdResultJSONResponse{Id: savedID}}, nil
}

// DeleteMemberLog: DELETE /api/member/logs/{id}
func (h *handlers) DeleteMemberLog(ctx context.Context, req apigen.DeleteMemberLogRequestObject) (apigen.DeleteMemberLogResponseObject, error) {
	s := h.s
	m, err := s.requireMember(ctx)
	if err != nil {
		return nil, err
	}
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		mm, err := q.MemLockMember(ctx, m.ID)
		if err != nil {
			return err
		}
		if err := s.requireMemberCanLog(ctx, q, mm); err != nil {
			return err
		}
		cur, err := q.MemGetOwnLog(ctx, store.MemGetOwnLogParams{ID: req.Id, MemberID: mm.ID})
		if isNoRows(err) {
			return errLogNotFound
		}
		if err != nil {
			return err
		}
		if cur.EnteredBy != "member" {
			return errLogFromCoach
		}
		if !s.inLogWindow(cur.Date.Time) {
			return errLogDateWindow
		}
		if _, err := q.MemDeleteLog(ctx, store.MemDeleteLogParams{ID: cur.ID, PlanID: cur.PlanID, MemberID: mm.ID}); err != nil {
			return err
		}
		return s.audit(ctx, q, memberActor(mm), "member.log.delete", "member", mm.ID, map[string]any{"itemId": cur.ID})
	})
	if err != nil {
		return nil, err
	}
	return apigen.DeleteMemberLog200JSONResponse{OkJSONResponse: apigen.OkJSONResponse(ok())}, nil
}

// inLogWindow: Datum (UTC-Mitternacht wie pgtype.Date) liegt zwischen heute-14 und heute (Studio-Zeit).
func (s *Server) inLogWindow(d time.Time) bool {
	today := s.today()
	day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
	return !day.After(today) && !day.Before(today.AddDate(0, 0, -memberLogMaxAgeDays))
}
