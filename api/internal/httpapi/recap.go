package httpapi

// Wochenrecap des Kunden (Regeln wie web/lib/mock-backend.ts: recap, submitRecap, buildRecapState).

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

var errRecapDone = Fail(409, "Du hast den Recap für diese Woche schon abgeschickt.")

// recapConfig: Recap-Einstellungen mit nicht-leeren Listen (für die Antwort).
func recapConfig(st apigen.SiteSettings) apigen.RecapConfig {
	cfg := st.Recap
	if cfg.Questions == nil {
		cfg.Questions = []apigen.RecapQuestion{}
	}
	if cfg.Scale.Skip == nil {
		cfg.Scale.Skip = []float32{}
	}
	return cfg
}

// memberRecapState baut den Recap-Zustand eines Kunden (Konfiguration, aktuelle Woche, bisherige Einträge).
func (s *Server) memberRecapState(ctx context.Context, q *store.Queries, memberID string, st apigen.SiteSettings) (apigen.RecapState, error) {
	entries, err := memberRecaps(ctx, q, memberID)
	if err != nil {
		return apigen.RecapState{}, err
	}
	week, weekStart := isoWeekOf(s.now().In(s.loc))
	out := apigen.RecapState{
		Config: recapConfig(st), CurrentWeek: week, CurrentWeekStart: weekStart.Format("2006-01-02"), Entries: entries,
	}
	for i := range entries {
		if entries[i].Week == week {
			out.Current = &entries[i]
			break
		}
	}
	return out, nil
}

// GetMemberRecap: GET /api/member/recap
func (h *handlers) GetMemberRecap(ctx context.Context, _ apigen.GetMemberRecapRequestObject) (apigen.GetMemberRecapResponseObject, error) {
	s := h.s
	m, err := s.requireMember(ctx)
	if err != nil {
		return nil, err
	}
	st, err := s.loadSettings(ctx, nil)
	if err != nil {
		return nil, err
	}
	state, err := s.memberRecapState(ctx, s.q, m.ID, st)
	if err != nil {
		return nil, err
	}
	return apigen.GetMemberRecap200JSONResponse(state), nil
}

// recapParseAnswers prüft die Antworten gegen die Fragen aus den Einstellungen (unbekannte Schlüssel werden ignoriert).
func recapParseAnswers(cfg apigen.RecapConfig, in apigen.RecapAnswers) (map[string]any, error) {
	allowed := recapScaleValues(cfg.Scale.Min, cfg.Scale.Max, cfg.Scale.Skip)
	answers := map[string]any{}
	for _, q := range cfg.Questions {
		var v any
		if raw, ok := in[q.Id]; ok {
			b, err := raw.MarshalJSON()
			if err != nil || json.Unmarshal(b, &v) != nil {
				return nil, Fail(400, "Ungültige Antwort.")
			}
		}
		if v == nil || v == "" {
			if q.Required != nil && *q.Required {
				return nil, Fail(400, "Bitte beantworte alle Pflichtfragen.")
			}
			continue
		}
		switch q.Type {
		case "yesno":
			b, ok := v.(bool)
			if !ok {
				return nil, Fail(400, "Ungültige Antwort bei einer Ja/Nein-Frage.")
			}
			answers[q.Id] = b
		case "scale":
			n, ok := v.(float64)
			if !ok || math.IsNaN(n) || !recapContains(allowed, n) {
				msg := fmt.Sprintf("Bitte wähle einen Wert von %g bis %g", cfg.Scale.Min, cfg.Scale.Max)
				if len(cfg.Scale.Skip) > 0 {
					skips := make([]string, 0, len(cfg.Scale.Skip))
					for _, sk := range cfg.Scale.Skip {
						skips = append(skips, fmt.Sprintf("%g", sk))
					}
					msg += " (ohne " + strings.Join(skips, ", ") + ")"
				}
				return nil, Fail(400, msg+".")
			}
			answers[q.Id] = n
		default:
			t, ok := v.(string)
			if !ok {
				return nil, Fail(400, "Ungültige Antwort.")
			}
			answers[q.Id] = cleanText(t, 1000)
		}
	}
	return answers, nil
}

func recapContains(list []float64, v float64) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// SubmitMemberRecap: POST /api/member/recap — einmal je ISO-Woche (zweites Mal 409).
func (h *handlers) SubmitMemberRecap(ctx context.Context, req apigen.SubmitMemberRecapRequestObject) (apigen.SubmitMemberRecapResponseObject, error) {
	s := h.s
	m, err := s.requireMember(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	var state apigen.RecapState
	err = s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		// Sperre je Kunde: zwei gleichzeitige Absendungen laufen nacheinander
		if _, err := q.MemLockMember(ctx, m.ID); err != nil {
			return err
		}
		st, err := s.loadSettings(ctx, q)
		if err != nil {
			return err
		}
		cfg := recapConfig(st)
		answers, err := recapParseAnswers(cfg, req.Body.Answers)
		if err != nil {
			return err
		}
		now := s.now().In(s.loc)
		week, weekStart := isoWeekOf(now)
		days, err := s.memberSessionDays(ctx, q, m.ID, weekStart, weekStart.AddDate(0, 0, 6))
		if err != nil {
			return err
		}
		sessions := len(days)
		if max := int(cfg.MaxSessions); sessions > max {
			sessions = max
		}
		if sessions < 0 {
			sessions = 0
		}
		comps, score := computeScore(cfg, answers, sessions)
		ab, err := json.Marshal(answers)
		if err != nil {
			return err
		}
		cb, err := json.Marshal(comps)
		if err != nil {
			return err
		}
		id, err := q.MemInsertRecap(ctx, store.MemInsertRecapParams{
			MemberID: m.ID, Week: week, WeekStart: pgDate(weekStart), Answers: ab, Sessions: int32(sessions),
			Components: cb, Score: pgNum(float64(score)),
		})
		if isNoRows(err) {
			return errRecapDone
		}
		if err != nil {
			return err
		}
		if err := s.audit(ctx, q, memberActor(m), "recap.submit", "recap", id, map[string]any{"week": week}); err != nil {
			return err
		}
		state, err = s.memberRecapState(ctx, q, m.ID, st)
		return err
	})
	if err != nil {
		return nil, err
	}
	return apigen.SubmitMemberRecap201JSONResponse(state), nil
}
