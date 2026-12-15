package httpapi

// Stammdaten eines Kunden (MemberInput) prüfen und anwenden. Regeln wie applyMemberInput in mock-admin-backend.ts.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

var (
	memberTokenRe = regexp.MustCompile(`^[\w-]+$`)
	// errMemberEmailTaken: E-Mail gehört schon einem anderen Kunden → 409.
	errMemberEmailTaken = Fail(409, "Diese E-Mail-Adresse wird schon von einem anderen Kunden verwendet.")
	errMemberNotFound   = Fail(404, "Kunde nicht gefunden.")
)

// ---------------------------------------------------------------- Welche Felder stehen im Body?
//
// oapi-codegen kann bei `*string` nicht unterscheiden, ob ein Feld fehlt oder `null` ist. Das Frontend löscht
// Datumsfelder aber mit `null` und schickt manchmal nur ein Feld (z. B. nextMeasurementDue). Die Middleware
// memberBodyKeys merkt sich darum die Schlüssel des JSON-Bodys im Context. Ohne sie gilt: Feld nicht gesetzt = unverändert
// (löschen geht dann nur mit leerem String).

type memberKeysCtx struct{}

// memberBodyKeys liest bei POST /api/admin/members und PUT /api/admin/members/{id} die Schlüssel des JSON-Bodys
// (ohne den Body zu verändern). Muss nach limitBody im Router eingehängt sein.
func (s *Server) memberBodyKeys(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimSuffix(r.URL.Path, "/")
		isCreate := r.Method == http.MethodPost && p == "/api/admin/members"
		isUpdate := r.Method == http.MethodPut && strings.HasPrefix(p, "/api/admin/members/") && strings.Count(p, "/") == 4
		if (isCreate || isUpdate) && r.Body != nil {
			b, err := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(b))
			if err == nil {
				var m map[string]json.RawMessage
				if json.Unmarshal(b, &m) == nil {
					keys := make(map[string]bool, len(m))
					for k := range m {
						keys[k] = true
					}
					r = r.WithContext(context.WithValue(r.Context(), memberKeysCtx{}, keys))
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

type memberPresence map[string]bool

func memberPresenceFrom(ctx context.Context) memberPresence {
	k, _ := ctx.Value(memberKeysCtx{}).(map[string]bool)
	return k
}

// has: steht das Feld im Body? Ohne Schlüsselliste zählt ein gesetzter Wert (nonNil).
func (p memberPresence) has(key string, nonNil bool) bool {
	if p == nil {
		return nonNil
	}
	return p[key]
}

// ---------------------------------------------------------------- Entwurf und Anwenden

// memberDraft sind die Stammdaten, die der Admin ändern darf.
type memberDraft struct {
	Email, Name, Phone, Goal, Tariff, Notes string
	Active                                  bool
	Groups                                  []string
	Birthday, TrialStart, TrialEnd, NextDue *time.Time
}

func memberDraftOf(m store.Member) memberDraft {
	d := memberDraft{
		Email: m.Email, Name: m.Name, Phone: m.Phone, Goal: m.Goal, Tariff: m.Tariff, Notes: m.Notes,
		Active: m.Active, Groups: memberStrs(m.Groups),
	}
	for _, x := range []struct {
		to **time.Time
		d  pgtype.Date
	}{{&d.Birthday, m.Birthday}, {&d.TrialStart, m.TrialStart}, {&d.TrialEnd, m.TrialEnd}, {&d.NextDue, m.NextMeasurementDue}} {
		if x.d.Valid {
			t := x.d.Time
			*x.to = &t
		}
	}
	return d
}

func memberDateVal(t *time.Time) pgtype.Date {
	if t == nil {
		return pgtype.Date{}
	}
	return pgDate(*t)
}

// memberField: Pflichtfeld („X ist ein Pflichtfeld.“ / „X ist zu lang.“).
func memberField(v *string, label string, max int) (string, error) {
	var t string
	if v != nil {
		t = cleanText(*v, max+1)
	}
	if t == "" {
		return "", Fail(400, label+" ist ein Pflichtfeld.")
	}
	if len([]rune(t)) > max {
		return "", Fail(400, label+" ist zu lang.")
	}
	return t, nil
}

// memberOptDate: leer/null → nil, sonst gültiges Datum.
func memberOptDate(v *string, set bool, label string, cur *time.Time) (*time.Time, error) {
	if !set {
		return cur, nil
	}
	if v == nil || strings.TrimSpace(*v) == "" {
		return nil, nil
	}
	t, err := parseDate(*v, label)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// memberApply wendet die gesetzten Felder an und liefert deren Namen (fürs Protokoll, nie die Werte).
func memberApply(d *memberDraft, in apigen.MemberInput, p memberPresence) ([]string, error) {
	var fields []string
	var err error
	if p.has("name", in.Name != nil) {
		if d.Name, err = memberField(in.Name, "Name", 120); err != nil {
			return nil, err
		}
		fields = append(fields, "name")
	}
	if p.has("email", in.Email != nil) {
		e, err := memberField(in.Email, "E-Mail", 200)
		if err != nil {
			return nil, err
		}
		norm, ok := normEmail(e)
		if !ok {
			return nil, Fail(400, "Bitte gib eine gültige E-Mail-Adresse an.")
		}
		d.Email = norm
		fields = append(fields, "email")
	}
	if p.has("phone", in.Phone != nil) {
		ph := optText(in.Phone, 30)
		if !validPhone(ph) {
			return nil, Fail(400, "Bitte gib eine gültige Telefonnummer an.")
		}
		d.Phone = ph
		fields = append(fields, "phone")
	}
	if p.has("birthday", in.Birthday != nil) {
		if d.Birthday, err = memberOptDate(in.Birthday, true, "Geburtsdatum", d.Birthday); err != nil {
			return nil, err
		}
		fields = append(fields, "birthday")
	}
	if p.has("goal", in.Goal != nil) {
		d.Goal = optText(in.Goal, 300)
		fields = append(fields, "goal")
	}
	if p.has("active", in.Active != nil) {
		if in.Active == nil {
			return nil, Fail(400, "Ungültiger Wert für „aktiv“.")
		}
		d.Active = *in.Active
		fields = append(fields, "active")
	}
	if p.has("tariff", in.Tariff != nil) {
		t := optText(in.Tariff, 40)
		if !memberTokenRe.MatchString(t) {
			return nil, Fail(400, "Bitte wähle einen Tarif.")
		}
		d.Tariff = t
		fields = append(fields, "tariff")
	}
	if p.has("groups", in.Groups != nil) {
		if in.Groups == nil || len(*in.Groups) > 20 {
			return nil, Fail(400, "Ungültige Gruppen.")
		}
		groups := []string{}
		seen := map[string]bool{}
		for _, g := range *in.Groups {
			g = strings.ToLower(cleanText(g, 40))
			if g == "" {
				continue
			}
			if !memberTokenRe.MatchString(g) {
				return nil, Fail(400, "Gruppen dürfen nur Buchstaben, Ziffern und Bindestriche enthalten.")
			}
			if !seen[g] {
				seen[g] = true
				groups = append(groups, g)
			}
		}
		d.Groups = groups
		fields = append(fields, "groups")
	}
	if p.has("trialStart", in.TrialStart != nil) {
		if d.TrialStart, err = memberOptDate(in.TrialStart, true, "Beginn der Testphase", d.TrialStart); err != nil {
			return nil, err
		}
		fields = append(fields, "trialStart")
	}
	if p.has("trialEnd", in.TrialEnd != nil) {
		if d.TrialEnd, err = memberOptDate(in.TrialEnd, true, "Ende der Testphase", d.TrialEnd); err != nil {
			return nil, err
		}
		fields = append(fields, "trialEnd")
	}
	if d.TrialStart != nil && d.TrialEnd != nil && d.TrialEnd.Before(*d.TrialStart) {
		return nil, Fail(400, "Das Ende der Testphase liegt vor dem Beginn.")
	}
	if p.has("notes", in.Notes != nil) {
		if in.Notes != nil {
			d.Notes = memberLongText(*in.Notes, 10_000)
		} else {
			d.Notes = ""
		}
		fields = append(fields, "notes")
	}
	if p.has("nextMeasurementDue", in.NextMeasurementDue != nil) {
		if d.NextDue, err = memberOptDate(in.NextMeasurementDue, true, "Nächste Messung", d.NextDue); err != nil {
			return nil, err
		}
		fields = append(fields, "nextMeasurementDue")
	}
	return fields, nil
}
