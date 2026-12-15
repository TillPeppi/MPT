package httpapi

// Gemeinsame Lader und Umwandlungen für Kundenakten (Kundenbereich, Admin-Akte, Export):
// Pläne mit Logs und Sätzen, Messungen, Check-ups, Recaps, Bestellungen, Buchungen.
// Interne Felder (Check-up-Notizen, adminNote, internalNote) gibt es nur mit admin=true.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"sort"
	"strings"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

// memberCustomerNoteKey: Das Check-up hat in der Datenbank nur eine Spalte `note` (intern). Die Notiz für den
// Kunden liegt deshalb unter diesem reservierten Schlüssel in `screen` (kein Messpunkt, nie als Befund ausgegeben).
const memberCustomerNoteKey = "_customerNote"

var memberIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// memberNewID erzeugt eine ID wie die Mock-API: Präfix + Zufall (hier 16 Hex-Zeichen).
func memberNewID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

func memberStrs(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// memberProfile: Kunde aus Kundensicht (ohne interne Felder).
func (s *Server) memberProfile(m store.Member) apigen.MemberProfile {
	return apigen.MemberProfile{
		Id: m.ID, Role: apigen.RoleCustomer, Name: m.Name, Email: m.Email, Phone: m.Phone, Active: m.Active,
		Tariff: m.Tariff, Groups: memberStrs(m.Groups), CreatedAt: tsStr(m.CreatedAt),
		NextMeasurementDue: datePtr(m.NextMeasurementDue),
	}
}

// memberAdminView: Kunde aus Admin-Sicht (mit Notizblock, Testphase, Passwort-/Einladungsstatus).
func (s *Server) memberAdminView(m store.Member) apigen.AdminMember {
	return apigen.AdminMember{
		Id: m.ID, Role: apigen.RoleCustomer, Name: m.Name, Email: m.Email, Phone: m.Phone, Active: m.Active,
		Tariff: m.Tariff, Groups: memberStrs(m.Groups), CreatedAt: tsStr(m.CreatedAt),
		NextMeasurementDue: datePtr(m.NextMeasurementDue), Notes: m.Notes, Birthday: datePtr(m.Birthday), Goal: m.Goal,
		TrialStart: datePtr(m.TrialStart), TrialEnd: datePtr(m.TrialEnd),
		HasPassword:  m.PasswordHash != nil,
		InviteOpen:   m.InviteHash != nil && m.InviteExpiresAt.Valid && m.InviteExpiresAt.Time.After(s.now()),
		SelfTracking: m.SelfTracking,
	}
}

// ---------------------------------------------------------------- Pläne, Logs, Sätze

// memberPlans lädt alle Pläne eines Kunden mit Logs und Sätzen (Reihenfolge wie angelegt, Logs nach Datum).
func memberPlans(ctx context.Context, q *store.Queries, memberID string) ([]apigen.Plan, error) {
	plans, err := q.MemListPlans(ctx, memberID)
	if err != nil {
		return nil, err
	}
	logs, err := q.MemListLogs(ctx, memberID)
	if err != nil {
		return nil, err
	}
	sets, err := q.MemListLogSets(ctx, memberID)
	if err != nil {
		return nil, err
	}
	setsByLog := map[string]map[string][]apigen.SetValue{}
	for _, st := range sets { // sortiert nach Log, Übung, Satznummer
		byEx := setsByLog[st.LogID]
		if byEx == nil {
			byEx = map[string][]apigen.SetValue{}
			setsByLog[st.LogID] = byEx
		}
		byEx[st.ExerciseID] = append(byEx[st.ExerciseID], apigen.SetValue{
			Reps: numPtr(st.Reps), Kg: numPtr(st.Kg), Sec: numPtr(st.Sec), M: numPtr(st.M), Kcal: numPtr(st.Kcal),
		})
	}
	logsByPlan := map[string][]apigen.TrainingLog{}
	for _, l := range logs {
		sm := setsByLog[l.ID]
		if sm == nil {
			sm = map[string][]apigen.SetValue{}
		}
		logsByPlan[l.PlanID] = append(logsByPlan[l.PlanID], apigen.TrainingLog{
			Id: l.ID, DayId: l.DayID, Date: dateStr(l.Date), Note: ptr(l.Note), Sets: sm,
			EnteredBy: ptr(apigen.TrainingLogEnteredBy(l.EnteredBy)),
		})
	}
	out := make([]apigen.Plan, 0, len(plans))
	for _, p := range plans {
		days := []apigen.PlanDay{}
		if err := json.Unmarshal(p.Days, &days); err != nil {
			return nil, err
		}
		pl := logsByPlan[p.ID]
		if pl == nil {
			pl = []apigen.TrainingLog{}
		}
		for i := range days {
			if days[i].Exercises == nil {
				days[i].Exercises = []apigen.Exercise{}
			}
		}
		out = append(out, apigen.Plan{
			Id: p.ID, Title: p.Title, Status: apigen.PlanStatus(p.Status), Start: dateStr(p.StartDate), End: datePtr(p.EndDate),
			Goal: ptr(p.Goal), Note: ptr(p.Note), Days: days, Logs: pl,
		})
	}
	return out, nil
}

// ---------------------------------------------------------------- Messungen

func memberMeasurementToAPI(m store.Measurement) apigen.Measurement {
	out := apigen.Measurement{
		Id: m.ID, Date: dateStr(m.Date), Weight: numPtr(m.Weight), LeanMass: numPtr(m.LeanMass), Bodyfat: numPtr(m.Bodyfat),
	}
	var skin, girth map[string]float32
	if json.Unmarshal(m.Skinfolds, &skin) == nil && len(skin) > 0 {
		out.Skinfolds = &skin
	}
	if json.Unmarshal(m.Girths, &girth) == nil && len(girth) > 0 {
		out.Girths = &girth
	}
	if m.Note != "" {
		out.Note = ptr(m.Note)
	}
	return out
}

// memberMeasurements: nach Datum aufsteigend (Kundenbereich) bzw. absteigend (desc, Admin-Akte).
func memberMeasurements(ctx context.Context, q *store.Queries, memberID string, desc bool) ([]apigen.Measurement, error) {
	rows, err := q.MemListMeasurements(ctx, memberID)
	if err != nil {
		return nil, err
	}
	out := make([]apigen.Measurement, 0, len(rows))
	for _, r := range rows {
		out = append(out, memberMeasurementToAPI(r))
	}
	if desc {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out, nil
}

// ---------------------------------------------------------------- Check-ups

// memberScreen trennt die Befunde von der Kunden-Notiz (siehe memberCustomerNoteKey).
func memberScreen(raw []byte) (map[string]apigen.CheckupFinding, string) {
	all := map[string]apigen.CheckupFinding{}
	_ = json.Unmarshal(raw, &all)
	note := all[memberCustomerNoteKey].Note
	delete(all, memberCustomerNoteKey)
	return all, note
}

// memberScreenJSON baut `screen` für die Datenbank (Befunde + Kunden-Notiz unter dem reservierten Schlüssel).
func memberScreenJSON(findings map[string]apigen.CheckupFinding, customerNote string) ([]byte, error) {
	all := make(map[string]apigen.CheckupFinding, len(findings)+1)
	for k, v := range findings {
		all[k] = v
	}
	if customerNote != "" {
		all[memberCustomerNoteKey] = apigen.CheckupFinding{Note: customerNote}
	}
	return json.Marshal(all)
}

// memberCheckupAdmin: komplettes Check-up (nur Admin).
func memberCheckupAdmin(c store.Checkup) apigen.CheckUp {
	screen, cn := memberScreen(c.Screen)
	return apigen.CheckUp{
		Id: c.ID, Date: dateStr(c.Date), MeasurementId: c.MeasurementID, PlanId: c.PlanID,
		Screen: screen, Note: c.Note, CustomerNote: ptr(cn), CreatedAt: tsStr(c.CreatedAt),
	}
}

// memberCheckupCustomer: Kundensicht, nur auffällige Punkte (Reihenfolge der Punkte aus den Einstellungen) und
// die Kunden-Notiz, nie interne Notizen.
func memberCheckupCustomer(c store.Checkup, order map[string]int) apigen.MemberCheckup {
	screen, cn := memberScreen(c.Screen)
	flags := []string{}
	for id, f := range screen {
		if f.Flag {
			flags = append(flags, id)
		}
	}
	sort.Slice(flags, func(i, j int) bool {
		oi, iok := order[flags[i]]
		oj, jok := order[flags[j]]
		switch {
		case iok && jok:
			return oi < oj
		case iok != jok:
			return iok
		}
		return flags[i] < flags[j]
	})
	return apigen.MemberCheckup{
		Id: c.ID, Date: dateStr(c.Date), MeasurementId: c.MeasurementID, PlanId: c.PlanID, Flags: flags, CustomerNote: cn,
	}
}

// ---------------------------------------------------------------- Recaps

func memberRecapToAPI(r store.Recap) (apigen.RecapEntry, error) {
	answers := apigen.RecapAnswers{}
	if err := json.Unmarshal(r.Answers, &answers); err != nil {
		return apigen.RecapEntry{}, err
	}
	var comps apigen.RecapScores
	if err := json.Unmarshal(r.Components, &comps); err != nil {
		return apigen.RecapEntry{}, err
	}
	return apigen.RecapEntry{
		Id: r.ID, MemberId: r.MemberID, Week: r.Week, WeekStart: dateStr(r.WeekStart), Answers: answers,
		Sessions: float32(r.Sessions), Components: comps, Score: num(r.Score), CreatedAt: tsStr(r.CreatedAt),
	}, nil
}

func memberRecaps(ctx context.Context, q *store.Queries, memberID string) ([]apigen.RecapEntry, error) {
	rows, err := q.MemListRecaps(ctx, memberID)
	if err != nil {
		return nil, err
	}
	out := make([]apigen.RecapEntry, 0, len(rows))
	for _, r := range rows {
		e, err := memberRecapToAPI(r)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// ---------------------------------------------------------------- Buchungen, Termine, Bestellungen

func memberBookingsToAPI(rows []store.Booking) []apigen.Booking {
	out := make([]apigen.Booking, 0, len(rows))
	for _, b := range rows {
		out = append(out, toAPIBooking(b))
	}
	return out
}

func memberAppointments(ctx context.Context, q *store.Queries, memberID string, admin bool) ([]apigen.Appointment, error) {
	rows, err := q.MemListAppointments(ctx, memberID)
	if err != nil {
		return nil, err
	}
	out := make([]apigen.Appointment, 0, len(rows))
	for _, a := range rows {
		out = append(out, toAPIAppointment(a, admin))
	}
	return out, nil
}

// memberOrdersToAPI hängt die Positionen an (eine Abfrage für alle Bestellungen).
func memberOrdersToAPI(ctx context.Context, q *store.Queries, rows []store.Order, admin bool) ([]apigen.Order, error) {
	ids := make([]string, 0, len(rows))
	for _, o := range rows {
		ids = append(ids, o.ID)
	}
	items := map[string][]store.OrderItem{}
	if len(ids) > 0 {
		all, err := q.MemListOrderItems(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, it := range all {
			items[it.OrderID] = append(items[it.OrderID], it)
		}
	}
	out := make([]apigen.Order, 0, len(rows))
	for _, o := range rows {
		out = append(out, toAPIOrder(o, items[o.ID], admin))
	}
	return out, nil
}

func memberOrders(ctx context.Context, q *store.Queries, memberID string, admin bool) ([]apigen.Order, error) {
	rows, err := q.MemListOrders(ctx, memberID)
	if err != nil {
		return nil, err
	}
	return memberOrdersToAPI(ctx, q, rows, admin)
}

// ---------------------------------------------------------------- Texte

// memberLongText kürzt Freitext auf max Zeichen, entfernt Steuerzeichen (außer Zeilenumbruch/Tab), trimmt nicht.
func memberLongText(v string, max int) string {
	v = strings.ToValidUTF8(v, "")
	v = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r == '\r' {
			return r
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, v)
	if r := []rune(v); len(r) > max {
		v = string(r[:max])
	}
	return v
}
