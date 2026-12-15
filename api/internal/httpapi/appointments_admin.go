package httpapi

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

// ListAdminAppointments: GET /api/admin/appointments. Alle Termine, neueste zuerst, inkl. interner Notiz.
func (h *handlers) ListAdminAppointments(ctx context.Context, _ apigen.ListAdminAppointmentsRequestObject) (apigen.ListAdminAppointmentsResponseObject, error) {
	if _, err := h.s.requireAdmin(ctx, permStaff); err != nil {
		return nil, err
	}
	rows, err := h.s.q.ApListAll(ctx)
	if err != nil {
		return nil, err
	}
	return apigen.ListAdminAppointments200JSONResponse{AppointmentListJSONResponse: apigen.AppointmentListJSONResponse{Appointments: apptList(rows, true)}}, nil
}

// CreateAdminAppointment: POST /api/admin/appointments. Legt einen Termin direkt als bestätigt an.
func (h *handlers) CreateAdminAppointment(ctx context.Context, req apigen.CreateAdminAppointmentRequestObject) (apigen.CreateAdminAppointmentResponseObject, error) {
	a, err := h.s.requireAdmin(ctx, permStaff)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, bookingErrBody
	}
	if !apptValidType(req.Body.Type) {
		return nil, Fail(400, "Bitte wähle eine Terminart.")
	}
	d, t, err := apptSlot(req.Body.Slot, "Termin")
	if err != nil {
		return nil, err
	}
	note := apptNote(req.Body.Note, apptNoteMax)
	var created store.Appointment
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		m, err := q.BkGetMember(ctx, cleanText(req.Body.MemberId, 64))
		if isNoRows(err) {
			return Fail(404, "Kunde nicht gefunden.")
		}
		if err != nil {
			return err
		}
		created, err = q.ApInsert(ctx, store.ApInsertParams{
			MemberID: m.ID, Name: m.Name, Email: m.Email, Type: string(req.Body.Type), Status: "confirmed",
			PreferredDate: d, PreferredStart: t, Note: note, ConfirmedDate: d, ConfirmedStart: t,
		})
		if err != nil {
			return err
		}
		if err := h.s.audit(ctx, q, adminActor(a), "appointment.create", "appointment", created.ID, map[string]any{"memberId": m.ID, "type": string(req.Body.Type)}); err != nil {
			return err
		}
		return h.s.notify(ctx, q, m.ID, "appointment_confirmed", apptPayload(created, d, t))
	})
	if err != nil {
		return nil, err
	}
	return apigen.CreateAdminAppointment201JSONResponse{AppointmentOneJSONResponse: apigen.AppointmentOneJSONResponse{Appointment: toAPIAppointment(created, true)}}, nil
}

// DecideAppointment: POST /api/admin/appointments/{id}. Anfrage bestätigen (optional anderer Termin), ablehnen oder Gegenvorschlag machen.
func (h *handlers) DecideAppointment(ctx context.Context, req apigen.DecideAppointmentRequestObject) (apigen.DecideAppointmentResponseObject, error) {
	adm, err := h.s.requireAdmin(ctx, permStaff)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, bookingErrBody
	}
	raw, err := req.Body.MarshalJSON()
	if err != nil {
		return nil, bookingErrBody
	}
	var dec struct {
		Action    string           `json:"action"`
		AdminNote *string          `json:"adminNote"`
		Note      *string          `json:"note"`
		Slot      *apigen.TimeSlot `json:"slot"`
	}
	if json.Unmarshal(raw, &dec) != nil {
		return nil, bookingErrBody
	}
	if dec.Action != "confirm" && dec.Action != "decline" && dec.Action != "counter" {
		return nil, Fail(400, "Ungültige Aktion.")
	}
	adminNote := apptNote(dec.AdminNote, apptNoteMax)
	var (
		slotD   pgtype.Date
		slotT   pgtype.Time
		hasSlot bool
	)
	if dec.Slot != nil {
		label := "Termin"
		if dec.Action == "counter" {
			label = "Gegenvorschlag"
		}
		if slotD, slotT, err = apptSlot(*dec.Slot, label); err != nil {
			return nil, err
		}
		hasSlot = true
	}
	if dec.Action == "counter" {
		if !hasSlot {
			return nil, Fail(400, "Gegenvorschlag: bitte ein gültiges Datum angeben.")
		}
		if h.s.studioDateTime(slotD, slotT).Before(h.s.now()) {
			return nil, Fail(400, "Der Gegenvorschlag liegt in der Vergangenheit.")
		}
	}
	id := cleanText(req.Id, 64)
	var out store.Appointment
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		a, err := q.ApGetForUpdate(ctx, id)
		if isNoRows(err) {
			return Fail(404, "Termin nicht gefunden.")
		}
		if err != nil {
			return err
		}
		if a.Status != "requested" && a.Status != "counter" {
			return Fail(409, "Diese Anfrage ist schon beantwortet.")
		}
		var kind string
		var when time.Time
		switch dec.Action {
		case "confirm":
			d, t := a.PreferredDate, a.PreferredStart
			if hasSlot {
				d, t = slotD, slotT
			}
			out, err = q.ApConfirm(ctx, store.ApConfirmParams{ID: a.ID, ConfirmedDate: d, ConfirmedStart: t, AdminNote: adminNote})
			kind, when = "appointment_confirmed", h.s.studioDateTime(d, t)
		case "decline":
			out, err = q.ApDecline(ctx, store.ApDeclineParams{ID: a.ID, DeclinedBy: ptr("admin"), AdminNote: adminNote})
			kind = "appointment_declined"
		default:
			out, err = q.ApCounter(ctx, store.ApCounterParams{ID: a.ID, ProposalDate: slotD, ProposalStart: slotT, ProposalNote: apptNote(dec.Note, apptProposalNoteMax), AdminNote: adminNote})
			kind, when = "appointment_counter", h.s.studioDateTime(slotD, slotT)
		}
		if err != nil {
			return err
		}
		if err := h.s.audit(ctx, q, adminActor(adm), "appointment."+dec.Action, "appointment", a.ID, map[string]any{"from": a.Status}); err != nil {
			return err
		}
		p := map[string]any{"appointmentId": a.ID, "type": a.Type}
		if !when.IsZero() {
			p["date"], p["start"] = when.Format(time.DateOnly), when.Format("15:04")
		}
		return h.s.notify(ctx, q, a.MemberID, kind, p)
	})
	if err != nil {
		return nil, err
	}
	return apigen.DecideAppointment200JSONResponse{AppointmentOneJSONResponse: apigen.AppointmentOneJSONResponse{Appointment: toAPIAppointment(out, true)}}, nil
}
