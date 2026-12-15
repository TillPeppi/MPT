package httpapi

// Einladung/Passwort-Reset (Trainer und Chef) sowie DSGVO-Export und Löschen (nur Chef).

import (
	"context"
	"encoding/json"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"mpt/api/internal/apigen"
	"mpt/api/internal/auth"
	"mpt/api/internal/store"
)

// CreateMemberInvite: POST /api/admin/members/{id}/invite
// Der Klartext-Token steht nur in der Antwort; gespeichert wird nur der Hash. Bestehende Sitzungen bleiben,
// bis der Kunde über den Link ein neues Passwort setzt (die Aktivierung beendet sie dann).
func (h *handlers) CreateMemberInvite(ctx context.Context, req apigen.CreateMemberInviteRequestObject) (apigen.CreateMemberInviteResponseObject, error) {
	s := h.s
	a, err := s.requireAdmin(ctx, permStaff)
	if err != nil {
		return nil, err
	}
	tok, hash, err := auth.NewToken()
	if err != nil {
		return nil, err
	}
	exp := time.Now().Add(s.cfg.InviteTTL) // echte Zeit: die DB prüft gegen now()
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		m, err := q.MemLockMember(ctx, req.Id)
		if isNoRows(err) {
			return errMemberNotFound
		}
		if err != nil {
			return err
		}
		if err := q.SetMemberInvite(ctx, store.SetMemberInviteParams{ID: m.ID, InviteHash: &hash, InviteExpiresAt: pgTS(exp)}); err != nil {
			return err
		}
		// Outbox: Mail mit Link folgt in Schritt 12. Der Token gehört nicht in die Outbox (der Link wird beim Versand
		// frisch erzeugt bzw. vom Admin weitergegeben).
		if err := s.notify(ctx, q, m.ID, "invite", map[string]any{"expiresAt": exp.UnixMilli()}); err != nil {
			return err
		}
		return s.audit(ctx, q, adminActor(a), "member.invite", "member", m.ID, map[string]any{"reset": m.PasswordHash != nil})
	})
	if err != nil {
		return nil, err
	}
	return apigen.CreateMemberInvite200JSONResponse{Token: tok, ExpiresAt: exp.UnixMilli()}, nil
}

// DeleteAdminMember: DELETE /api/admin/members/{id} — nur Chef (DSGVO: Löschung).
// Buchungen, Termine, Pläne, Logs, Messungen, Check-ups, Recaps, Sitzungen und Benachrichtigungen werden per Kaskade
// entfernt; Shop-Anfragen bleiben anonymisiert (Trigger, inkl. interner Notiz). Im Änderungsprotokoll bleiben die
// Einträge (nur anfügbar), verlieren aber Name und IP des Kunden (Trigger erlaubt nur dieses Leeren). Kontaktanfragen,
// in denen die E-Mail-Adresse des Kunden vorkommt, werden gelöscht.
func (h *handlers) DeleteAdminMember(ctx context.Context, req apigen.DeleteAdminMemberRequestObject) (apigen.DeleteAdminMemberResponseObject, error) {
	s := h.s
	a, err := s.requireAdmin(ctx, permOwner)
	if err != nil {
		return nil, err
	}
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		m, err := q.MemLockMember(ctx, req.Id)
		if isNoRows(err) {
			return errMemberNotFound
		}
		if err != nil {
			return err
		}
		if err := q.AnonymizeMemberAudit(ctx, m.ID); err != nil {
			return err
		}
		if m.Email != "" {
			if err := q.DeleteContactMessagesByEmail(ctx, m.Email); err != nil {
				return err
			}
		}
		if err := q.MemScrubNewsAudience(ctx, req.Id); err != nil {
			return err
		}
		if err := q.MemScrubCourseAudience(ctx, req.Id); err != nil {
			return err
		}
		if err := q.MemScrubParticipants(ctx, req.Id); err != nil {
			return err
		}
		if n, err := q.MemDeleteMember(ctx, req.Id); err != nil {
			return err
		} else if n == 0 {
			return errMemberNotFound
		}
		return s.audit(ctx, q, adminActor(a), "member.delete", "member", req.Id, nil)
	})
	if err != nil {
		return nil, err
	}
	return apigen.DeleteAdminMember200JSONResponse{OkJSONResponse: apigen.OkJSONResponse(ok())}, nil
}

// memberTSPtr: Zeitstempel oder nil (JSON null) bei NULL.
func memberTSPtr(ts pgtype.Timestamptz) *string {
	if !ts.Valid {
		return nil
	}
	return ptr(tsStr(ts))
}

var exportNameRe = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// ExportAdminMember: GET /api/admin/members/{id}/export — nur Chef (Auskunft nach Art. 15 DSGVO).
// Enthält alle Daten des Kunden außer Passwort- und Einladungs-Hash. Der Abruf steht im Protokoll.
func (h *handlers) ExportAdminMember(ctx context.Context, req apigen.ExportAdminMemberRequestObject) (apigen.ExportAdminMemberResponseObject, error) {
	s := h.s
	a, err := s.requireAdmin(ctx, permOwner)
	if err != nil {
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
	kunde := map[string]any{
		"id": m.ID, "name": m.Name, "email": m.Email, "phone": m.Phone, "birthday": datePtr(m.Birthday), "goal": m.Goal,
		"active": m.Active, "tariff": m.Tariff, "groups": memberStrs(m.Groups), "trialStart": datePtr(m.TrialStart),
		"trialEnd": datePtr(m.TrialEnd), "nextMeasurementDue": datePtr(m.NextMeasurementDue), "notes": m.Notes,
		"selfTracking": m.SelfTracking, "createdAt": tsStr(m.CreatedAt), "updatedAt": tsStr(m.UpdatedAt),
		"lastLoginAt": memberTSPtr(m.LastLoginAt),
	}
	plans, err := memberPlans(ctx, q, m.ID)
	if err != nil {
		return nil, err
	}
	ms, err := memberMeasurements(ctx, q, m.ID, true)
	if err != nil {
		return nil, err
	}
	cus, err := q.MemListCheckups(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	checkups := make([]apigen.CheckUp, 0, len(cus))
	for _, c := range cus {
		checkups = append(checkups, memberCheckupAdmin(c))
	}
	bks, err := q.MemListBookingsAll(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	aps, err := memberAppointments(ctx, q, m.ID, true)
	if err != nil {
		return nil, err
	}
	orders, err := memberOrders(ctx, q, m.ID, true)
	if err != nil {
		return nil, err
	}
	recaps, err := memberRecaps(ctx, q, m.ID)
	if err != nil {
		return nil, err
	}
	nts, err := q.MemListNotifications(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	notes := make([]map[string]any, 0, len(nts))
	for _, n := range nts {
		notes = append(notes, map[string]any{"kind": n.Kind, "createdAt": tsStr(n.CreatedAt), "sentAt": memberTSPtr(n.SentAt)})
	}
	protokoll, err := memberExportAudit(ctx, q, m.ID)
	if err != nil {
		return nil, err
	}
	kontakt, err := memberExportContacts(ctx, q, m.Email)
	if err != nil {
		return nil, err
	}
	body := apigen.AnyObject{
		"exportedAt":      isoTime(s.now()),
		"hinweis":         "Auskunft nach Art. 15 DSGVO: alle zu dieser Person gespeicherten Daten (ohne Passwort-Hash).",
		"kunde":           kunde,
		"plaene":          plans,
		"messungen":       ms,
		"checkups":        checkups,
		"buchungen":       memberBookingsToAPI(bks),
		"termine":         aps,
		"shopAnfragen":    orders,
		"recaps":          recaps,
		"mitteilungen":    notes,
		"protokoll":       protokoll,
		"kontaktanfragen": kontakt,
	}
	if err := s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		return s.audit(ctx, q, adminActor(a), "member.export", "member", m.ID, nil)
	}); err != nil {
		return nil, err
	}
	name := `attachment; filename="mpt-export-` + exportNameRe.ReplaceAllString(m.ID, "") + `.json"`
	return apigen.ExportAdminMember200JSONResponse{Body: body, Headers: apigen.ExportAdminMember200ResponseHeaders{ContentDisposition: &name}}, nil
}

// memberExportAudit: Protokolleinträge, in denen der Kunde handelt oder Gegenstand ist. Name und IP stehen nur bei
// Einträgen des Kunden selbst (bei Aktionen von Mitarbeitenden nur Art, Zeit und Aktion, keine Daten Dritter).
func memberExportAudit(ctx context.Context, q *store.Queries, memberID string) ([]map[string]any, error) {
	rows, err := q.ListAuditForMemberExport(ctx, memberID)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		e := map[string]any{
			"at": tsStr(r.At), "actorType": r.ActorType, "action": r.Action, "entity": r.Entity, "entityId": r.EntityID,
			"details": json.RawMessage(r.Details),
		}
		if r.ActorType == "member" {
			e["actorName"], e["ip"] = r.ActorName, r.Ip
		}
		out = append(out, e)
	}
	return out, nil
}

// memberExportContacts: Kontaktanfragen, deren Felder die E-Mail-Adresse des Kunden enthalten.
func memberExportContacts(ctx context.Context, q *store.Queries, email string) ([]map[string]any, error) {
	out := []map[string]any{}
	if email == "" {
		return out, nil
	}
	rows, err := q.ListContactMessagesByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out = append(out, map[string]any{
			"id": r.ID, "formId": r.FormID, "fields": json.RawMessage(r.Fields), "ip": r.Ip, "createdAt": tsStr(r.CreatedAt),
		})
	}
	return out, nil
}
