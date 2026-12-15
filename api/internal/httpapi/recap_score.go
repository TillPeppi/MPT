package httpapi

// Reine Funktionen für Wochenrecap und MPT Performance Score (1:1 wie web/lib/recap.ts).

import (
	"fmt"
	"math"
	"time"

	"mpt/api/internal/apigen"
)

// recapScoreKeys: Bestandteile des Scores in fester Reihenfolge.
var recapScoreKeys = []string{"training", "schlaf", "ernaehrung", "energie"}

// isoWeekOf liefert ISO-8601-Woche („2026-W47“) und Montag der Woche (als Datum um 00:00 UTC) zu einem Zeitpunkt in Studio-Zeit.
func isoWeekOf(t time.Time) (string, time.Time) {
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	monday := d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
	y, w := d.ISOWeek()
	return fmt.Sprintf("%d-W%02d", y, w), monday
}

// recapScaleValues: erlaubte Skalenwerte, z. B. 1–6 und 8–10 (Skala ohne 7).
func recapScaleValues(min, max float32, skip []float32) []float64 {
	var out []float64
	for v := float64(min); v <= float64(max); v++ {
		skipped := false
		for _, s := range skip {
			if float64(s) == v {
				skipped = true
				break
			}
		}
		if !skipped {
			out = append(out, v)
		}
	}
	return out
}

// jsRound rundet wie JavaScript Math.round (Halbwerte nach oben).
func jsRound(v float64) float64 { return math.Floor(v + 0.5) }

func recapToPct(v float64, cfg apigen.RecapConfig) float64 {
	span := float64(cfg.Scale.Max - cfg.Scale.Min)
	if span <= 0 {
		return 0
	}
	return (v - float64(cfg.Scale.Min)) / span * 100
}

// recapQuestionPct: Anteil 0–100 einer beantworteten Frage (nil = fließt nicht ein).
func recapQuestionPct(q apigen.RecapQuestion, v any, cfg apigen.RecapConfig) *float64 {
	switch x := v.(type) {
	case bool:
		if q.Type == "yesno" {
			p := 0.0
			if x {
				p = 100
			}
			return &p
		}
	case float64:
		if q.Type == "scale" {
			p := recapToPct(x, cfg)
			return &p
		}
	}
	return nil
}

func recapWeight(w apigen.RecapScores, key string) float64 {
	switch key {
	case "training":
		return float64(w.Training)
	case "schlaf":
		return float64(w.Schlaf)
	case "ernaehrung":
		return float64(w.Ernaehrung)
	default:
		return float64(w.Energie)
	}
}

// computeScore: MPT Performance Score = gewichteter Mittelwert der Bestandteile Training, Schlaf, Ernährung, Energie (je 0–100).
// Training = Mittel aus der Selbsteinschätzung und den besuchten Einheiten der Woche (max. maxSessions).
func computeScore(cfg apigen.RecapConfig, answers map[string]any, sessions int) (apigen.RecapScores, int) {
	var comps apigen.RecapScores
	weighted, total := 0.0, 0.0
	for _, key := range recapScoreKeys {
		var parts []float64
		for _, q := range cfg.Questions {
			if q.Score == nil || string(*q.Score) != key {
				continue
			}
			if p := recapQuestionPct(q, answers[q.Id], cfg); p != nil {
				parts = append(parts, *p)
			}
		}
		var all []float64
		if len(parts) > 0 {
			sum := 0.0
			for _, p := range parts {
				sum += p
			}
			all = append(all, sum/float64(len(parts)))
		}
		if key == "training" && cfg.MaxSessions > 0 {
			all = append(all, math.Min(float64(sessions), float64(cfg.MaxSessions))/float64(cfg.MaxSessions)*100)
		}
		if len(all) == 0 {
			continue
		}
		sum := 0.0
		for _, p := range all {
			sum += p
		}
		value := sum / float64(len(all))
		rounded := float32(jsRound(value))
		switch key {
		case "training":
			comps.Training = rounded
		case "schlaf":
			comps.Schlaf = rounded
		case "ernaehrung":
			comps.Ernaehrung = rounded
		default:
			comps.Energie = rounded
		}
		w := recapWeight(cfg.Weights, key)
		weighted += value * w
		total += w
	}
	if total <= 0 {
		return comps, 0
	}
	return comps, int(jsRound(weighted / total))
}
