package httpapi

// Feld-Schema der Website-Inhalte (Port von web/lib/admin-schema.ts). Eine Quelle für die Validierung von
// Seitenabschnitten, Sammlungen und Einstellungen: Der Admin bearbeitet nur DATEN, das Layout bleibt im Code.
// contentSanitize liefert nur bekannte Schlüssel zurück – unbekannte Felder aus dem Request kommen nie in die Datenbank.

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// cf beschreibt ein Feld. k ist ein Punkt-Pfad (z. B. "settings.contact.street").
type cf struct {
	k, l   string
	t      string // text|textarea|link|image|date|time|month|datetime|number|toggle|select|strings|images|days|numbers|memberIds|list|allowed
	max    int    // Textlänge bzw. max. Listeneinträge (0 = Standard)
	req    bool
	min    *float64
	hi     *float64
	isInt  bool
	opts   []string
	num    bool // select: Wert als Zahl speichern
	fields []cf
}

func fText(k, l string, max int, req bool) cf { return cf{k: k, l: l, t: "text", max: max, req: req} }
func fArea(k, l string, max int) cf           { return cf{k: k, l: l, t: "textarea", max: max} }
func fLink(k, l string) cf                    { return cf{k: k, l: l, t: "link"} }
func fImage(k, l string, req bool) cf         { return cf{k: k, l: l, t: "image", req: req} }
func fDate(k, l string, req bool) cf          { return cf{k: k, l: l, t: "date", req: req} }
func fTime(k, l string, req bool) cf          { return cf{k: k, l: l, t: "time", req: req} }
func fMonth(k, l string, req bool) cf         { return cf{k: k, l: l, t: "month", req: req} }
func fDatetime(k, l string, req bool) cf      { return cf{k: k, l: l, t: "datetime", req: req} }
func fToggle(k, l string) cf                  { return cf{k: k, l: l, t: "toggle"} }
func fStrings(k, l string) cf                 { return cf{k: k, l: l, t: "strings"} }
func fImages(k, l string) cf                  { return cf{k: k, l: l, t: "images"} }
func fDays(k, l string) cf                    { return cf{k: k, l: l, t: "days"} }
func fNumbers(k, l string) cf                 { return cf{k: k, l: l, t: "numbers"} }
func fMemberIDs(k, l string) cf               { return cf{k: k, l: l, t: "memberIds"} }
func fAllowed(k, l string) cf                 { return cf{k: k, l: l, t: "allowed"} }
func fSelect(k, l string, num bool, opts ...string) cf {
	return cf{k: k, l: l, t: "select", opts: opts, num: num}
}
func fNumber(k, l string, min, hi float64, isInt bool) cf {
	return cf{k: k, l: l, t: "number", min: &min, hi: &hi, isInt: isInt}
}
func fNumberFree(k, l string) cf { return cf{k: k, l: l, t: "number"} }
func fList(k, l string, max int, fields ...cf) cf {
	return cf{k: k, l: l, t: "list", max: max, fields: fields}
}

var contentDefaultMax = map[string]int{"text": 200, "textarea": 20_000, "link": 500, "image": 500, "date": 10, "time": 5, "month": 7, "datetime": 16}

var (
	cDateRe     = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	cTimeRe     = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
	cMonthRe    = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)
	cDatetimeRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T([01]\d|2[0-3]):[0-5]\d$`)
	// Links: relativer Pfad mit genau einem führenden „/“ (danach kein „/“ oder „\“), #Anker, mailto:, tel:, http(s)://.
	// Kein Backslash, keine Steuerzeichen, keine Leerzeichen (Browser lesen „/\host“ als „//host“).
	cLinkRe   = regexp.MustCompile(`(?i)^(#[\w\-/]*|/([^/\\\s\x00-\x1f\x7f][^\\\s\x00-\x1f\x7f]*)?|https?://[^\\\s\x00-\x1f\x7f]+|mailto:[^\\\s\x00-\x1f\x7f]+|tel:[^\\\s\x00-\x1f\x7f]+)$`)
	cImageRe  = regexp.MustCompile(`(?i)^(/(assets|uploads)/[\w\-./]+|https?://[^\s]+)$`)
	cIDItemRe = regexp.MustCompile(`^[\w-]+$`)
	cCtrlRe   = regexp.MustCompile("[\x00-\x08\x0B\x0C\x0E-\x1F]")
)

// contentClean: Steuerzeichen raus, Zeilenumbrüche vereinheitlichen.
func contentClean(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	return cCtrlRe.ReplaceAllString(s, "")
}

func isImageRef(s string) bool { return cImageRe.MatchString(s) && !strings.Contains(s, "..") }

func contentCheckText(f cf, v any) (string, error) {
	if v == nil {
		v = ""
	}
	str, ok := v.(string)
	if !ok {
		return "", Fail(400, fmt.Sprintf("„%s“: bitte einen Text angeben.", f.l))
	}
	var s string
	if f.t == "textarea" {
		s = strings.TrimSpace(contentClean(str))
	} else {
		s = strings.TrimSpace(strings.ReplaceAll(contentClean(str), "\n", " "))
	}
	if f.req && s == "" {
		return "", Fail(400, fmt.Sprintf("„%s“ ist ein Pflichtfeld.", f.l))
	}
	max := f.max
	if max == 0 {
		max = contentDefaultMax[f.t]
	}
	if utf8.RuneCountInString(s) > max {
		return "", Fail(400, fmt.Sprintf("„%s“ ist zu lang (höchstens %d Zeichen).", f.l, max))
	}
	if s == "" {
		return "", nil
	}
	bad := func(msg string) (string, error) { return "", Fail(400, fmt.Sprintf("„%s“: %s", f.l, msg)) }
	switch f.t {
	case "date":
		if !cDateRe.MatchString(s) {
			return bad("bitte ein gültiges Datum angeben.")
		}
		if _, err := time.Parse(time.DateOnly, s); err != nil {
			return bad("bitte ein gültiges Datum angeben.")
		}
	case "time":
		if !cTimeRe.MatchString(s) {
			return bad("bitte eine gültige Uhrzeit angeben.")
		}
	case "month":
		if !cMonthRe.MatchString(s) {
			return bad("bitte einen gültigen Monat angeben.")
		}
	case "datetime":
		if !cDatetimeRe.MatchString(s) {
			return bad("bitte Datum und Uhrzeit angeben.")
		}
		if _, err := time.Parse("2006-01-02T15:04", s); err != nil {
			return bad("bitte Datum und Uhrzeit angeben.")
		}
	case "link":
		if !cLinkRe.MatchString(s) || strings.TrimLeftFunc(str, unicode.IsSpace) != str {
			return bad("bitte einen gültigen Link angeben (z. B. #/kurse, /shop oder https://…).")
		}
	case "image":
		if !isImageRef(s) {
			return bad("bitte ein Bild aus der Auswahl oder hochgeladene Datei verwenden.")
		}
	}
	return s, nil
}

func contentStringArray(f cf, v any, itemRe func(string) bool) ([]string, error) {
	out := []string{}
	if v == nil {
		return out, nil
	}
	arr, ok := v.([]any)
	if !ok || len(arr) > 100 {
		return nil, Fail(400, fmt.Sprintf("„%s“: ungültige Liste.", f.l))
	}
	for _, x := range arr {
		str, ok := x.(string)
		if !ok {
			return nil, Fail(400, fmt.Sprintf("„%s“: ungültiger Eintrag.", f.l))
		}
		s := strings.TrimSpace(strings.ReplaceAll(contentClean(str), "\n", " "))
		if s == "" {
			continue
		}
		if utf8.RuneCountInString(s) > 500 {
			return nil, Fail(400, fmt.Sprintf("„%s“: ein Eintrag ist zu lang.", f.l))
		}
		if itemRe != nil && !itemRe(s) {
			return nil, Fail(400, fmt.Sprintf("„%s“: ungültiger Eintrag „%s“.", f.l, s))
		}
		out = append(out, s)
	}
	return out, nil
}

func contentGetPath(obj any, path string) any {
	cur := obj
	for _, part := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[part]
	}
	return cur
}

func contentHasPath(obj any, path string) bool {
	cur := obj
	parts := strings.Split(path, ".")
	for i, part := range parts {
		m, ok := cur.(map[string]any)
		if !ok {
			return false
		}
		v, ok := m[part]
		if !ok {
			return false
		}
		if i == len(parts)-1 {
			return true
		}
		cur = v
	}
	return false
}

func contentSetPath(obj map[string]any, path string, v any) {
	parts := strings.Split(path, ".")
	cur := obj
	for _, part := range parts[:len(parts)-1] {
		next, ok := cur[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[part] = next
		}
		cur = next
	}
	cur[parts[len(parts)-1]] = v
}

func contentSelectKey(raw any) string {
	switch v := raw.(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	return fmt.Sprint(raw)
}

// contentSanitize prüft die Eingabe gegen die Felddefinition und liefert nur bekannte Schlüssel.
// strict: auch fehlende Pflichtfelder bemängeln (Neuanlage); sonst nur vorhandene Schlüssel prüfen.
func contentSanitize(fields []cf, input any, strict bool) (map[string]any, error) {
	in, ok := input.(map[string]any)
	if !ok {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	out := map[string]any{}
	for _, f := range fields {
		if f.k == "" {
			continue
		}
		if !strict && !contentHasPath(in, f.k) {
			continue
		}
		raw := contentGetPath(in, f.k)
		var v any
		switch f.t {
		case "toggle":
			if raw != nil {
				if _, ok := raw.(bool); !ok {
					return nil, Fail(400, fmt.Sprintf("„%s“: ungültiger Wert.", f.l))
				}
			}
			b, _ := raw.(bool)
			v = b
		case "number":
			if raw == nil || raw == "" {
				d := 0.0
				if f.min != nil {
					d = *f.min
				}
				v = d
				break
			}
			n, ok := raw.(float64)
			if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
				return nil, Fail(400, fmt.Sprintf("„%s“: bitte eine Zahl angeben.", f.l))
			}
			if f.isInt && n != math.Trunc(n) {
				return nil, Fail(400, fmt.Sprintf("„%s“: bitte eine ganze Zahl angeben.", f.l))
			}
			if f.min != nil && n < *f.min {
				return nil, Fail(400, fmt.Sprintf("„%s“: mindestens %s.", f.l, strconv.FormatFloat(*f.min, 'f', -1, 64)))
			}
			if f.hi != nil && n > *f.hi {
				return nil, Fail(400, fmt.Sprintf("„%s“: höchstens %s.", f.l, strconv.FormatFloat(*f.hi, 'f', -1, 64)))
			}
			// Zahlen ohne Grenzen trotzdem begrenzen (JSONB, Anzeige)
			if math.Abs(n) > 1e12 {
				return nil, Fail(400, fmt.Sprintf("„%s“: Zahl zu groß.", f.l))
			}
			v = n
		case "select":
			key := contentSelectKey(raw)
			if !slices.Contains(f.opts, key) {
				return nil, Fail(400, fmt.Sprintf("„%s“: bitte eine Auswahl treffen.", f.l))
			}
			if f.num {
				n, _ := strconv.ParseFloat(key, 64)
				v = n
			} else {
				v = key
			}
		case "strings":
			a, err := contentStringArray(f, raw, nil)
			if err != nil {
				return nil, err
			}
			v = a
		case "images":
			a, err := contentStringArray(f, raw, isImageRef)
			if err != nil {
				return nil, err
			}
			v = a
		case "memberIds":
			a, err := contentStringArray(f, raw, cIDItemRe.MatchString)
			if err != nil {
				return nil, err
			}
			v = a
		case "days":
			days := []float64{}
			if raw != nil {
				arr, ok := raw.([]any)
				if !ok || len(arr) > 14 {
					return nil, Fail(400, fmt.Sprintf("„%s“: ungültige Tage.", f.l))
				}
				for _, x := range arr {
					d, ok := x.(float64)
					if !ok || d != math.Trunc(d) || d < 0 || d > 6 {
						return nil, Fail(400, fmt.Sprintf("„%s“: ungültige Tage.", f.l))
					}
					if !slices.Contains(days, d) {
						days = append(days, d)
					}
				}
				slices.Sort(days)
			}
			v = days
		case "numbers":
			nums := []float64{}
			if raw != nil {
				arr, ok := raw.([]any)
				if !ok || len(arr) > 30 {
					return nil, Fail(400, fmt.Sprintf("„%s“: ungültige Zahlen.", f.l))
				}
				for _, x := range arr {
					n, ok := x.(float64)
					if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
						return nil, Fail(400, fmt.Sprintf("„%s“: ungültige Zahlen.", f.l))
					}
					nums = append(nums, n)
				}
			}
			v = nums
		case "allowed":
			o, _ := raw.(map[string]any)
			res := map[string]any{}
			for _, key := range []string{"tariffs", "groups", "memberIds"} {
				a, err := contentStringArray(f, o[key], cIDItemRe.MatchString)
				if err != nil {
					return nil, err
				}
				res[key] = a
			}
			v = res
		case "list":
			list := []any{}
			if raw != nil {
				arr, ok := raw.([]any)
				max := f.max
				if max == 0 {
					max = 100
				}
				if !ok || len(arr) > max {
					return nil, Fail(400, fmt.Sprintf("„%s“: ungültige Liste.", f.l))
				}
				for _, entry := range arr {
					e, err := contentSanitize(f.fields, entry, true)
					if err != nil {
						return nil, err
					}
					list = append(list, e)
				}
			}
			v = list
		default:
			s, err := contentCheckText(f, raw)
			if err != nil {
				return nil, err
			}
			v = s
		}
		contentSetPath(out, f.k, v)
	}
	return out, nil
}
