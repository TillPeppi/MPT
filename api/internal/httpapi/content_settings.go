package httpapi

// Admin: Einstellungen je Abschnitt speichern (Port von saveSettings/validateSection der Mock-API).

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

var (
	cEmailRe    = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	cFormIDRe   = regexp.MustCompile(`^[a-z0-9-]+$`)
	cQuestionRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`)
	cPointRe    = regexp.MustCompile(`^[A-Za-z0-9]+$`)
)

func contentCheckEmails(list, label string) error {
	if strings.TrimSpace(list) == "" {
		return nil
	}
	for _, e := range strings.Split(list, ",") {
		e = strings.TrimSpace(e)
		if !cEmailRe.MatchString(e) || len(e) > 200 {
			return Fail(400, fmt.Sprintf("%s: „%s“ ist keine gültige E-Mail-Adresse.", label, e))
		}
	}
	return nil
}

func contentToMin(t string) int {
	return int(t[0]-'0')*600 + int(t[1]-'0')*60 + int(t[3]-'0')*10 + int(t[4]-'0')
}

// contentSanitizeHours: Öffnungszeiten prüfen und sortiert zurückgeben.
func contentSanitizeHours(v map[string]any) (map[string]any, error) {
	weekIn, _ := v["week"].(map[string]any)
	week := map[string]any{}
	for d := 0; d <= 6; d++ {
		key := fmt.Sprint(d)
		list := [][2]string{}
		if raw, present := weekIn[key]; present && raw != nil {
			ranges, ok := raw.([]any)
			if !ok || len(ranges) > 10 {
				return nil, Fail(400, "Ungültige Öffnungszeiten.")
			}
			for _, r := range ranges {
				pair, ok := r.([]any)
				if !ok || len(pair) != 2 {
					return nil, Fail(400, "Öffnungszeiten: bitte gültige Uhrzeiten angeben.")
				}
				from, ok1 := pair[0].(string)
				to, ok2 := pair[1].(string)
				if !ok1 || !ok2 || !cTimeRe.MatchString(from) || !cTimeRe.MatchString(to) {
					return nil, Fail(400, "Öffnungszeiten: bitte gültige Uhrzeiten angeben.")
				}
				if contentToMin(from) >= contentToMin(to) {
					return nil, Fail(400, "Öffnungszeiten: „von“ muss vor „bis“ liegen.")
				}
				list = append(list, [2]string{from, to})
			}
		}
		sort.Slice(list, func(i, j int) bool { return list[i][0] < list[j][0] })
		arr := make([]any, 0, len(list))
		for _, p := range list {
			arr = append(arr, []any{p[0], p[1]})
		}
		week[key] = arr
	}
	exceptions := []map[string]any{}
	if raw, present := v["exceptions"]; present && raw != nil {
		list, ok := raw.([]any)
		if !ok || len(list) > 200 {
			return nil, Fail(400, "Ungültige Öffnungszeiten.")
		}
		for _, x := range list {
			e, _ := x.(map[string]any)
			date, _ := e["date"].(string)
			if date == "" {
				return nil, Fail(400, "Ausnahme: bitte ein Datum angeben.")
			}
			if _, err := parseDate(date, "Datum der Ausnahme"); err != nil {
				return nil, err
			}
			closed := e["closed"] == true
			ex := map[string]any{"date": date, "closed": closed}
			if !closed {
				from, ok1 := e["from"].(string)
				to, ok2 := e["to"].(string)
				if !ok1 || !ok2 || !cTimeRe.MatchString(from) || !cTimeRe.MatchString(to) || contentToMin(from) >= contentToMin(to) {
					return nil, Fail(400, "Ausnahme: bitte gültige Uhrzeiten angeben oder „geschlossen“ wählen.")
				}
				ex["from"], ex["to"] = from, to
			}
			if n, _ := e["note"].(string); cleanText(n, 120) != "" {
				ex["note"] = cleanText(n, 120)
			}
			exceptions = append(exceptions, ex)
		}
	}
	sort.SliceStable(exceptions, func(i, j int) bool { return exceptions[i]["date"].(string) < exceptions[j]["date"].(string) })
	note, _ := v["note"].(string)
	return map[string]any{"week": week, "note": cleanText(note, 200), "exceptions": exceptions}, nil
}

func contentMaps(v any) []map[string]any {
	out := []map[string]any{}
	if arr, ok := v.([]any); ok {
		for _, x := range arr {
			if m, ok := x.(map[string]any); ok {
				out = append(out, m)
			}
		}
	}
	return out
}

// contentValidateSection: abschnittsspezifische Regeln. doc = bisherige Daten {settings, forms}, clean = geprüfte Eingabe.
func contentValidateSection(section string, doc, clean map[string]any, pages []store.Page) error {
	// Neue Werte vor bisherigen (für Regeln über mehrere Felder)
	pick := func(path string) any {
		if contentHasPath(clean, path) {
			return contentGetPath(clean, path)
		}
		return contentGetPath(doc, path)
	}
	switch section {
	case "studio":
		if e, _ := contentGetPath(clean, "settings.contact.email").(string); e != "" {
			return contentCheckEmails(e, "E-Mail")
		}
	case "forms":
		s1, _ := contentGetPath(clean, "settings.booking.recipients").(string)
		if err := contentCheckEmails(s1, "Empfänger Buchungen"); err != nil {
			return err
		}
		s2, _ := contentGetPath(clean, "settings.shop.recipients").(string)
		if err := contentCheckEmails(s2, "Empfänger Shop"); err != nil {
			return err
		}
		ids := map[string]bool{}
		for _, f := range contentMaps(contentGetPath(clean, "forms")) {
			id, _ := f["id"].(string)
			if !cFormIDRe.MatchString(id) {
				return Fail(400, fmt.Sprintf("Formular-ID „%s“: nur Kleinbuchstaben, Ziffern und Bindestriche.", id))
			}
			if ids[id] {
				return Fail(400, fmt.Sprintf("Die Formular-ID „%s“ ist doppelt vergeben.", id))
			}
			ids[id] = true
			rec, _ := f["recipients"].(string)
			if err := contentCheckEmails(rec, fmt.Sprintf("Empfänger von „%s“", id)); err != nil {
				return err
			}
		}
		if contentHasPath(clean, "forms") {
			for _, p := range pages {
				var blocks []map[string]any
				_ = json.Unmarshal(p.Blocks, &blocks)
				for _, b := range blocks {
					props, _ := b["props"].(map[string]any)
					if fid, _ := props["formId"].(string); fid != "" && !ids[fid] {
						return Fail(400, fmt.Sprintf("Das Formular „%s“ wird auf der Seite „%s“ verwendet und kann nicht entfernt werden.", fid, p.Title))
					}
				}
			}
		}
	case "recap":
		seen := map[string]bool{}
		for _, q := range contentMaps(contentGetPath(clean, "settings.recap.questions")) {
			id, _ := q["id"].(string)
			if !cQuestionRe.MatchString(id) {
				return Fail(400, fmt.Sprintf("Frage-ID „%s“: nur Buchstaben und Ziffern, beginnend mit einem Buchstaben.", id))
			}
			if seen[id] {
				return Fail(400, fmt.Sprintf("Die Frage-ID „%s“ ist doppelt vergeben.", id))
			}
			seen[id] = true
		}
		min, ok1 := pick("settings.recap.scale.min").(float64)
		max, ok2 := pick("settings.recap.scale.max").(float64)
		if ok1 && ok2 {
			if min >= max {
				return Fail(400, "Skala: der kleinste Wert muss kleiner als der größte sein.")
			}
			skip, _ := pick("settings.recap.scale.skip").([]float64)
			if skipAny, ok := pick("settings.recap.scale.skip").([]any); ok {
				for _, x := range skipAny {
					if n, ok := x.(float64); ok {
						skip = append(skip, n)
					}
				}
			}
			for _, v := range skip {
				if v != math.Trunc(v) || v <= min || v >= max {
					return Fail(400, "Skala: ausgelassene Werte müssen ganze Zahlen zwischen kleinstem und größtem Wert sein.")
				}
			}
		}
		allZero, all := true, true
		for _, k := range []string{"training", "schlaf", "ernaehrung", "energie"} {
			w, ok := pick("settings.recap.weights." + k).(float64)
			if !ok {
				all = false
				break
			}
			if w != 0 {
				allZero = false
			}
		}
		if all && allZero {
			return Fail(400, "Mindestens ein Score-Teil braucht ein Gewicht größer als 0.")
		}
	case "checkup":
		seen := map[string]bool{}
		for _, p := range contentMaps(contentGetPath(clean, "settings.checkup.points")) {
			id, _ := p["id"].(string)
			if !cPointRe.MatchString(id) {
				return Fail(400, fmt.Sprintf("Punkt-ID „%s“: nur Buchstaben und Ziffern.", id))
			}
			if seen[id] {
				return Fail(400, fmt.Sprintf("Die Punkt-ID „%s“ ist doppelt vergeben.", id))
			}
			seen[id] = true
		}
	}
	return nil
}

// SaveSettings: PUT /api/admin/settings/{section}
func (h *handlers) SaveSettings(ctx context.Context, req apigen.SaveSettingsRequestObject) (apigen.SaveSettingsResponseObject, error) {
	a, err := h.s.requireAdmin(ctx, permContent)
	if err != nil {
		return nil, err
	}
	section := string(req.Section)
	fields, known := contentSections[section]
	if !known {
		return nil, Fail(404, "Unbekannter Bereich.")
	}
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	body := map[string]any(*req.Body)
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if err := q.ContentLock(ctx, "content:site"); err != nil {
			return err
		}
		settings, forms, version := map[string]any{}, []any{}, int32(0)
		d, err := q.GetSiteDoc(ctx)
		switch {
		case isNoRows(err):
		case err != nil:
			return err
		default:
			settings, forms, version = contentObj(d.Settings), contentArr(d.Forms), d.Version
		}
		doc := map[string]any{"settings": settings, "forms": forms}

		changed := []string{}
		if section == "hours" {
			hours, err := contentSanitizeHours(body)
			if err != nil {
				return err
			}
			settings["hours"] = hours
			changed = append(changed, "settings.hours")
		} else {
			clean, err := contentSanitize(fields, body, false)
			if err != nil {
				return err
			}
			var pages []store.Page
			if section == "forms" {
				if pages, err = q.ListPages(ctx); err != nil {
					return err
				}
			}
			if err := contentValidateSection(section, doc, clean, pages); err != nil {
				return err
			}
			for _, f := range fields {
				if !contentHasPath(clean, f.k) {
					continue
				}
				v := contentGetPath(clean, f.k)
				if f.k == "settings.recap.questions" {
					qs := contentMaps(v)
					for _, qq := range qs {
						if sc, _ := qq["score"].(string); sc == "" {
							qq["score"] = nil
						}
						if sec, _ := qq["section"].(string); sec == "" {
							delete(qq, "section")
						}
					}
					v = qs
				}
				contentSetPath(doc, f.k, v)
				changed = append(changed, f.k)
			}
		}
		sRaw, err := json.Marshal(doc["settings"])
		if err != nil {
			return err
		}
		fRaw, err := json.Marshal(doc["forms"])
		if err != nil {
			return err
		}
		if err := q.UpsertSiteDoc(ctx, store.UpsertSiteDocParams{Settings: sRaw, Forms: fRaw, Version: version + 1}); err != nil {
			return err
		}
		return h.s.audit(ctx, q, adminActor(a), "content.settings_save", "settings", section, map[string]any{"fields": changed})
	})
	if err != nil {
		return nil, err
	}
	return apigen.SaveSettings200JSONResponse{OkJSONResponse: apigen.OkJSONResponse{Ok: true}}, nil
}
