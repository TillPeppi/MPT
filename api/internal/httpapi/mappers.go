package httpapi

// Gemeinsame Umwandlungen DB → API, die mehrere Bereiche brauchen (Kundenbereich, Admin-Akte, Dashboard).
// Grundregel: Interne Felder (adminNote, internalNote, members.notes) nur bei admin=true.

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgtype"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

// num: numeric → float32 (NULL → 0).
func num(n pgtype.Numeric) float32 {
	f, err := n.Float64Value()
	if err != nil || !f.Valid {
		return 0
	}
	return float32(f.Float64)
}

// numPtr: numeric → *float32 (NULL → nil).
func numPtr(n pgtype.Numeric) *float32 {
	if !n.Valid {
		return nil
	}
	v := num(n)
	return &v
}

// pgNum: float → numeric (2 Nachkommastellen).
func pgNum(f float64) pgtype.Numeric {
	var n pgtype.Numeric
	_ = n.Scan(jsonNumber(f))
	return n
}

func jsonNumber(f float64) string {
	b, _ := json.Marshal(f)
	return string(b)
}

func toAPIBooking(b store.Booking) apigen.Booking {
	out := apigen.Booking{
		Id: b.ID, CourseId: b.CourseID, Date: dateStr(b.Date), Start: clockStr(b.StartTime), Title: b.Title,
		MemberId: b.MemberID, Name: b.Name, Email: b.Email, Status: apigen.BookingStatus(b.Status),
		SeriesId: b.SeriesID, CreatedAt: tsStr(b.CreatedAt), By: apigen.BookingBy(b.BookedBy),
		Attended: b.Attended,
	}
	if b.CancelledAt.Valid {
		out.CancelledAt = ptr(tsStr(b.CancelledAt))
	}
	if b.LateCancel {
		out.LateCancel = ptr(true)
	}
	if len(b.Participants) > 0 && string(b.Participants) != "[]" {
		var ps []apigen.Participant
		if json.Unmarshal(b.Participants, &ps) == nil {
			out.Participants = &ps
		}
	}
	return out
}

func timeSlot(d pgtype.Date, t pgtype.Time) *apigen.TimeSlot {
	if !d.Valid {
		return nil
	}
	return &apigen.TimeSlot{Date: dateStr(d), Start: clockStr(t)}
}

// toAPIAppointment: admin=false entfernt adminNote (Kundensicht).
func toAPIAppointment(a store.Appointment, admin bool) apigen.Appointment {
	out := apigen.Appointment{
		Id: a.ID, MemberId: a.MemberID, Name: a.Name, Email: a.Email,
		Type: apigen.AppointmentType(a.Type), Status: apigen.AppointmentStatus(a.Status),
		Preferred: *timeSlot(a.PreferredDate, a.PreferredStart), Alternative: timeSlot(a.AlternativeDate, a.AlternativeStart),
		Confirmed: timeSlot(a.ConfirmedDate, a.ConfirmedStart),
		CreatedAt: tsStr(a.CreatedAt), UpdatedAt: tsStr(a.UpdatedAt),
	}
	if a.Note != "" {
		out.Note = ptr(a.Note)
	}
	if a.DeclinedBy != nil {
		out.DeclinedBy = ptr(apigen.AppointmentDeclinedBy(*a.DeclinedBy))
	}
	if a.ProposalDate.Valid {
		out.Proposal = &struct {
			Date  string  `json:"date"`
			Note  *string `json:"note,omitempty"`
			Start string  `json:"start"`
		}{Date: dateStr(a.ProposalDate), Start: clockStr(a.ProposalStart)}
		if a.ProposalNote != "" {
			out.Proposal.Note = ptr(a.ProposalNote)
		}
	}
	if admin && a.AdminNote != "" {
		out.AdminNote = ptr(a.AdminNote)
	}
	return out
}

// toAPIOrder: admin=false entfernt internalNote (Kundensicht).
func toAPIOrder(o store.Order, items []store.OrderItem, admin bool) apigen.Order {
	out := apigen.Order{
		Id: o.ID, No: o.No, MemberId: o.MemberID, Status: apigen.OrderStatus(o.Status),
		Total: num(o.Total), CreatedAt: tsStr(o.CreatedAt), UpdatedAt: ptr(tsStr(o.UpdatedAt)),
		Items: make([]apigen.OrderItem, 0, len(items)),
	}
	out.Customer.Name, out.Customer.Email, out.Customer.Phone, out.Customer.Note =
		o.CustomerName, o.CustomerEmail, o.CustomerPhone, o.CustomerNote
	for _, it := range items {
		out.Items = append(out.Items, apigen.OrderItem{
			ProductId: it.ProductID, Name: it.Name, Variant: it.Variant,
			Qty: float32(it.Qty), Price: num(it.Price), Sum: num(it.Sum),
		})
	}
	if admin {
		out.InternalNote = ptr(o.InternalNote)
	}
	return out
}

// loadSettings liest die Website-Einstellungen (site_settings.settings) typisiert.
// Fehlt der Datensatz (leere DB), kommt ein leerer Wert zurück; Aufrufer nutzen dann Standardwerte.
func (s *Server) loadSettings(ctx context.Context, q *store.Queries) (apigen.SiteSettings, error) {
	var out apigen.SiteSettings
	if q == nil {
		q = s.q
	}
	raw, err := q.GetSiteSettingsJSON(ctx)
	if isNoRows(err) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(raw, &out)
	return out, err
}
