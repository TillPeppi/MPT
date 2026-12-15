package httpapi

// Prüfung der Unterressourcen einer Akte (Pläne, Logs, Messungen, Check-ups).
// Regeln und Fehlertexte wie parsePlan/parseLog/parseMeasurement/parseCheckup in mock-admin-backend.ts,
// dazu Obergrenzen für Größen und Zahlenbereiche.

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"mpt/api/internal/apigen"
)

// Obergrenzen (Mock: 14 Einheiten, 40 Übungen, 20 Sätze).
const (
	maxPlanDays        = 14
	maxDayExercises    = 40
	maxExerciseSets    = 20
	maxSetsPerExercise = 20
)

func rawMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	if m == nil {
		return map[string]any{}
	}
	return m
}

func rawString(v any) string {
	s, _ := v.(string)
	return s
}

// rawText: wie text() im Mock (trimmen, kürzen); kein String → "".
func rawText(v any, max int) string {
	if s, ok := v.(string); ok {
		return cleanText(s, max)
	}
	return ""
}

// rawField: Pflichtfeld („X ist ein Pflichtfeld.“ / „X ist zu lang.“).
func rawField(v any, label string, max int) (string, error) {
	s, _ := v.(string)
	t := cleanText(s, max+1)
	if t == "" {
		return "", Fail(400, label+" ist ein Pflichtfeld.")
	}
	if len([]rune(t)) > max {
		return "", Fail(400, label+" ist zu lang.")
	}
	return t, nil
}

// rawDate: leer/fehlend → nil, sonst gültiges Datum.
func rawDate(v any, label string) (*time.Time, error) {
	if v == nil || v == "" {
		return nil, nil
	}
	s, ok := v.(string)
	if !ok {
		return nil, Fail(400, label+": bitte ein gültiges Datum angeben.")
	}
	t, err := parseDate(s, label)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// rawNumOrNull: leer → nil; sonst endliche Zahl in [min, max], auf 2 Nachkommastellen gerundet.
func rawNumOrNull(v any, label string, min, max float64) (*float64, error) {
	if v == nil || v == "" {
		return nil, nil
	}
	n, ok := v.(float64)
	if !ok || math.IsNaN(n) || math.IsInf(n, 0) || n < min || n > max {
		return nil, Fail(400, fmt.Sprintf("%s: bitte einen Wert zwischen %g und %g angeben.", label, min, max))
	}
	r := math.Round(n*100) / 100
	return &r, nil
}

func keepID(v any, prefix string) string {
	if s, ok := v.(string); ok && memberIDRe.MatchString(s) {
		return s
	}
	return memberNewID(prefix)
}

// ---------------------------------------------------------------- Plan

type parsedPlan struct {
	Title, Status, Goal, Note string
	Start                     time.Time
	End                       *time.Time
	Days                      []apigen.PlanDay
	DaysJSON                  []byte
}

func parsePlan(raw map[string]any) (parsedPlan, error) {
	var p parsedPlan
	rawDays, _ := raw["days"].([]any)
	if len(rawDays) > maxPlanDays {
		return p, Fail(400, fmt.Sprintf("Ein Plan kann höchstens %d Einheiten haben.", maxPlanDays))
	}
	p.Days = make([]apigen.PlanDay, 0, len(rawDays))
	usedIDs := map[string]bool{}
	uniq := func(id string) (string, error) {
		if usedIDs[id] {
			return "", Fail(400, "Einheiten und Übungen brauchen eindeutige IDs.")
		}
		usedIDs[id] = true
		return id, nil
	}
	for _, rd := range rawDays {
		d := rawMap(rd)
		rawEx, _ := d["exercises"].([]any)
		if len(rawEx) > maxDayExercises {
			return p, Fail(400, fmt.Sprintf("Eine Einheit kann höchstens %d Übungen haben.", maxDayExercises))
		}
		exs := make([]apigen.Exercise, 0, len(rawEx))
		for _, re := range rawEx {
			e := rawMap(re)
			sets, ok := e["sets"].(float64)
			if !ok || sets != math.Trunc(sets) || sets < 0 || sets > maxExerciseSets {
				return p, Fail(400, fmt.Sprintf("Sätze: bitte eine ganze Zahl von 0 bis %d angeben.", maxExerciseSets))
			}
			rest, ok := e["rest"].(float64)
			if !ok || math.IsNaN(rest) || math.IsInf(rest, 0) || rest < 0 || rest > 900 {
				return p, Fail(400, "Pause: bitte Sekunden von 0 bis 900 angeben.")
			}
			name, err := rawField(e["name"], "Name der Übung", 120)
			if err != nil {
				return p, err
			}
			id, err := uniq(keepID(e["id"], "e"))
			if err != nil {
				return p, err
			}
			exs = append(exs, apigen.Exercise{
				Id: id, Group: rawText(e["group"], 6), Name: name, Sets: float32(sets), Reps: rawText(e["reps"], 20),
				Tempo: rawText(e["tempo"], 12), Rest: float32(math.Round(rest)), Note: ptr(rawText(e["note"], 300)),
			})
		}
		name, err := rawField(d["name"], "Name der Einheit", 80)
		if err != nil {
			return p, err
		}
		id, err := uniq(keepID(d["id"], "d"))
		if err != nil {
			return p, err
		}
		p.Days = append(p.Days, apigen.PlanDay{Id: id, Name: name, Exercises: exs})
	}
	p.Status = "active"
	if raw["status"] == "done" {
		p.Status = "done"
	}
	start, err := rawDate(raw["start"], "Start")
	if err != nil {
		return p, err
	}
	if start == nil {
		return p, Fail(400, "Start ist ein Pflichtfeld.")
	}
	p.Start = *start
	if p.End, err = rawDate(raw["end"], "Ende"); err != nil {
		return p, err
	}
	if p.End != nil && p.End.Before(p.Start) {
		return p, Fail(400, "Das Ende liegt vor dem Start.")
	}
	if p.Title, err = rawField(raw["title"], "Titel", 120); err != nil {
		return p, err
	}
	p.Goal, p.Note = rawText(raw["goal"], 300), rawText(raw["note"], 1000)
	p.DaysJSON, err = json.Marshal(p.Days)
	return p, err
}

// ---------------------------------------------------------------- Trainingslog

// parsedSet ist eine Zeile in log_sets (nur ausgefüllte Werte sind gesetzt).
type parsedSet struct {
	ExerciseID string   `json:"exercise_id"`
	SetNo      int      `json:"set_no"`
	Reps       *float64 `json:"reps"`
	Kg         *float64 `json:"kg"`
	Sec        *float64 `json:"sec"`
	M          *float64 `json:"m"`
	Kcal       *float64 `json:"kcal"`
}

type parsedLog struct {
	DayID, Note string
	Date        time.Time
	Sets        []parsedSet
}

func parseLog(days []apigen.PlanDay, raw map[string]any) (parsedLog, error) {
	var l parsedLog
	var day *apigen.PlanDay
	for i := range days {
		if days[i].Id == raw["dayId"] {
			day = &days[i]
			break
		}
	}
	if day == nil {
		return l, Fail(400, "Bitte wähle eine Einheit des Plans.")
	}
	date, err := rawDate(raw["date"], "Datum")
	if err != nil {
		return l, err
	}
	if date == nil {
		return l, Fail(400, "Datum ist ein Pflichtfeld.")
	}
	rawSets, _ := raw["sets"].(map[string]any)
	for _, ex := range day.Exercises {
		v, present := rawSets[ex.Id]
		if !present {
			continue
		}
		list, ok := v.([]any)
		if !ok || len(list) > maxSetsPerExercise {
			return l, Fail(400, "Ungültige Sätze.")
		}
		var rows []parsedSet
		filled := false
		for i, rs := range list {
			o := rawMap(rs)
			row := parsedSet{ExerciseID: ex.Id, SetNo: i + 1}
			for _, f := range []struct {
				key, label string
				max        float64
				dst        **float64
			}{
				{"reps", "Wiederholungen", 1000, &row.Reps}, {"kg", "Gewicht", 1000, &row.Kg}, {"sec", "Zeit", 36_000, &row.Sec},
				{"m", "Distanz", 100_000, &row.M}, {"kcal", "Kalorien", 10_000, &row.Kcal},
			} {
				n, err := rawNumOrNull(o[f.key], f.label, 0, f.max)
				if err != nil {
					return l, err
				}
				if n != nil {
					*f.dst = n
					filled = true
				}
			}
			rows = append(rows, row)
		}
		if filled {
			l.Sets = append(l.Sets, rows...)
		}
	}
	l.DayID, l.Date, l.Note = day.Id, *date, rawText(raw["note"], 500)
	return l, nil
}

// ---------------------------------------------------------------- Messung

type parsedMeasurement struct {
	Date                  time.Time
	Weight, LeanMass, Fat *float64
	Skinfolds, Girths     []byte
	Note                  string
}

func parseMeasurement(st apigen.SiteSettings, raw map[string]any) (parsedMeasurement, error) {
	var m parsedMeasurement
	date, err := rawDate(raw["date"], "Datum")
	if err != nil {
		return m, err
	}
	if date == nil {
		return m, Fail(400, "Datum ist ein Pflichtfeld.")
	}
	m.Date = *date
	pick := func(v any, points []apigen.MeasurePoint, label string, max float64) ([]byte, error) {
		o := rawMap(v)
		out := map[string]float64{}
		for _, pt := range points {
			n, err := rawNumOrNull(o[pt.Key], label, 0, max)
			if err != nil {
				return nil, err
			}
			if n != nil {
				out[pt.Key] = *n
			}
		}
		return json.Marshal(out)
	}
	if m.Weight, err = rawNumOrNull(raw["weight"], "Gewicht", 20, 400); err != nil {
		return m, err
	}
	if m.LeanMass, err = rawNumOrNull(raw["leanMass"], "Magermasse", 10, 300); err != nil {
		return m, err
	}
	if m.Fat, err = rawNumOrNull(raw["bodyfat"], "Körperfett", 1, 70); err != nil {
		return m, err
	}
	if m.Skinfolds, err = pick(raw["skinfolds"], st.Measure.Skinfolds, "Hautfalte", 100); err != nil {
		return m, err
	}
	if m.Girths, err = pick(raw["girths"], st.Measure.Girths, "Umfang", 300); err != nil {
		return m, err
	}
	m.Note = rawText(raw["note"], 500)
	return m, nil
}

// ---------------------------------------------------------------- Check-up

type parsedCheckup struct {
	Date                  time.Time
	MeasurementID, PlanID string
	Screen                map[string]apigen.CheckupFinding
	Note, CustomerNote    string
}

// parseCheckup prüft Datum, Screen (nur Punkte aus den Einstellungen) und Notizen. Die Verknüpfungen
// (measurementId/planId) prüft der Aufrufer gegen die Akte.
func parseCheckup(st apigen.SiteSettings, raw map[string]any) (parsedCheckup, error) {
	var c parsedCheckup
	date, err := rawDate(raw["date"], "Datum")
	if err != nil {
		return c, err
	}
	if date == nil {
		return c, Fail(400, "Datum ist ein Pflichtfeld.")
	}
	c.Date = *date
	c.MeasurementID, c.PlanID = rawString(raw["measurementId"]), rawString(raw["planId"])
	rawScreen := rawMap(raw["screen"])
	c.Screen = map[string]apigen.CheckupFinding{}
	for _, p := range st.Checkup.Points {
		f := rawMap(rawScreen[p.Id])
		flag := f["flag"] == true
		note := rawText(f["note"], 500)
		if flag || note != "" {
			c.Screen[p.Id] = apigen.CheckupFinding{Flag: flag, Note: note}
		}
	}
	if s, ok := raw["note"].(string); ok {
		c.Note = strings.TrimSpace(memberLongText(s, 3000))
	}
	if s, ok := raw["customerNote"].(string); ok {
		c.CustomerNote = strings.TrimSpace(memberLongText(s, 2000))
	}
	return c, nil
}
