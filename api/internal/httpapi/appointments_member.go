package httpapi

import (
	"context"
	"time"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

func apptList(rows []store.Appointment, admin bool) []apigen.Appointment {
	out := make([]apigen.Appointment, 0, len(rows))
	for _, a := range rows {
		out = append(out, toAPIAppointment(a, admin))
	}
	return out
}

// GetMemberAppointments: GET /api/member/appointments. Nur eigene Termine, ohne interne Admin-Notiz.
func (h *handlers) GetMemberAppointments(ctx context.Context, _ apigen.GetMemberAppointmentsRequestObject) (apigen.GetMemberAppointmentsResponseObject, error) {
	m, err := h.s.requireMember(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.s.q.ApListForMember(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	return apigen.GetMemberAppointments200JSONResponse{AppointmentListJSONResponse: apigen.AppointmentListJSONResponse{Appointments: apptList(rows, false)}}, nil
}

// RequestMemberAppointment: POST /api/member/appointments. Neue Terminanfrage (Status requested), höchstens 5 offene.
func (h *handlers) RequestMemberAppointment(ctx context.Context, req apigen.RequestMemberAppointmentRequestObject) (apigen.RequestMemberAppointmentResponseObject, error) {
	m, err := h.s.requireMember(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, bookingErrBody
	}
	if !apptValidType(req.Body.Type) {
		return nil, Fail(400, "Bitte wähle eine Terminart.")
	}
	st, err := h.s.loadSettings(ctx, nil)
	if err != nil {
		return nil, err
	}
	pd, pt, err := h.s.apptMemberSlot(st, req.Body.Preferred, "Wunschtermin")
	if err != nil {
		return nil, err
	}
	in := store.ApInsertParams{
		MemberID: m.ID, Name: m.Name, Email: m.Email, Type: string(req.Body.Type), Status: "requested",
		PreferredDate: pd, PreferredStart: pt, Note: apptNote(req.Body.Note, apptNoteMax),
	}
	if req.Body.Alternative != nil {
		if in.AlternativeDate, in.AlternativeStart, err = h.s.apptMemberSlot(st, *req.Body.Alternative, "Alternativtermin"); err != nil {
			return nil, err
		}
	}
	var created store.Appointment
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if err := q.ApLockMember(ctx, "appointments|"+m.ID); err != nil {
			return err
		}
		open, err := q.ApCountOpen(ctx, m.ID)
		if err != nil {
			return err
		}
		if open >= apptMaxOpen {
			return Fail(429, "Du hast bereits mehrere offene Terminanfragen. Bitte warte auf eine Antwort.")
		}
		if created, err = q.ApInsert(ctx, in); err != nil {
			return err
		}
		return h.s.audit(ctx, q, memberActor(m), "appointment.request", "appointment", created.ID, map[string]any{"type": in.Type})
	})
	if err != nil {
		return nil, err
	}
	return apigen.RequestMemberAppointment201JSONResponse{AppointmentOneJSONResponse: apigen.AppointmentOneJSONResponse{Appointment: toAPIAppointment(created, false)}}, nil
}

// RespondMemberAppointment: POST /api/member/appointments/respond.
// Auf einen Gegenvorschlag (counter): annehmen oder ablehnen. Ein bestätigter PT-Termin kann bis 24 Stunden vorher abgesagt werden.
func (h *handlers) RespondMemberAppointment(ctx context.Context, req apigen.RespondMemberAppointmentRequestObject) (apigen.RespondMemberAppointmentResponseObject, error) {
	m, err := h.s.requireMember(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, bookingErrBody
	}
	notFound := Fail(404, "Termin nicht gefunden.")
	id := cleanText(req.Body.Id, 64)
	if id == "" {
		return nil, notFound
	}
	accept := req.Body.Action == apigen.AppointmentRespondActionAccept
	if !accept && req.Body.Action != apigen.AppointmentRespondActionDecline {
		return nil, Fail(400, "Ungültige Antwort.")
	}
	var out store.Appointment
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		a, err := q.ApGetForMemberForUpdate(ctx, store.ApGetForMemberForUpdateParams{ID: id, MemberID: m.ID})
		if isNoRows(err) {
			return notFound
		}
		if err != nil {
			return err
		}
		switch {
		case a.Status == "counter" && a.ProposalDate.Valid:
			if accept {
				if !h.s.studioDateTime(a.ProposalDate, a.ProposalStart).After(h.s.now()) {
					return Fail(400, "Dieser Terminvorschlag liegt in der Vergangenheit und kann nicht mehr angenommen werden.")
				}
				out, err = q.ApMemberAccept(ctx, a.ID)
			} else {
				out, err = q.ApDecline(ctx, store.ApDeclineParams{ID: a.ID, DeclinedBy: ptr("member")})
			}
		case a.Status == "confirmed" && a.Type == "pt" && !accept:
			// Absage eines bestätigten PT-Termins durch den Kunden: bis 24 Stunden vorher
			if h.s.studioDateTime(a.ConfirmedDate, a.ConfirmedStart).Sub(h.s.now()) < apptCancelHours*time.Hour {
				return Fail(409, "Personal-Training-Termine kannst du bis 24 Stunden vorher selbst absagen. Bitte melde dich direkt beim Studio.")
			}
			out, err = q.ApDecline(ctx, store.ApDeclineParams{ID: a.ID, DeclinedBy: ptr("member")})
		default:
			return Fail(409, "Auf diesen Termin kannst du nicht mehr antworten.")
		}
		if err != nil {
			return err
		}
		return h.s.audit(ctx, q, memberActor(m), "appointment.respond", "appointment", a.ID, map[string]any{"action": string(req.Body.Action), "from": a.Status})
	})
	if err != nil {
		return nil, err
	}
	return apigen.RespondMemberAppointment200JSONResponse{AppointmentOneJSONResponse: apigen.AppointmentOneJSONResponse{Appointment: toAPIAppointment(out, false)}}, nil
}
