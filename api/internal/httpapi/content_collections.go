package httpapi

// Admin: Sammlungen (Kurse, Team, Bewertungen, Geschichten, Blog, Events, Challenges, Produkte, News).
// Kurse, Produkte und News liegen in Tabellen, die übrigen als JSONB in collection_items.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

var contentSlugReplacer = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss")
var contentSlugRe = regexp.MustCompile(`[^a-z0-9]+`)

func contentSlugify(s string) string {
	s = contentSlugRe.ReplaceAllString(contentSlugReplacer.Replace(strings.ToLower(s)), "-")
	s = strings.Trim(s, "-")
	if len(s) > 80 {
		s = strings.Trim(s[:80], "-")
	}
	return s
}

func contentNewID(prefix string) (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + "_" + hex.EncodeToString(b), nil
}

func contentStrings(v any) []string {
	out := []string{}
	if arr, ok := v.([]any); ok {
		for _, x := range arr {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	} else if arr, ok := v.([]string); ok {
		out = append(out, arr...)
	}
	return out
}

func contentStr(m map[string]any, k string) string { s, _ := m[k].(string); return s }
func contentNum(m map[string]any, k string) float64 {
	switch n := m[k].(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int16:
		return float64(n)
	case int32:
		return float64(n)
	case int64:
		return float64(n)
	}
	return 0
}

// contentLoadItem lädt einen Eintrag im API-Format (nil = gibt es nicht).
func (s *Server) contentLoadItem(ctx context.Context, q *store.Queries, name, id string) (map[string]any, error) {
	switch name {
	case "courses":
		r, err := q.GetCourse(ctx, id)
		if isNoRows(err) {
			return nil, nil
		}
		return contentCourseJSON(r, false), err
	case "products":
		r, err := q.GetProduct(ctx, id)
		if isNoRows(err) {
			return nil, nil
		}
		return contentProductJSON(r, false), err
	case "news":
		r, err := q.GetNews(ctx, id)
		if isNoRows(err) {
			return nil, nil
		}
		return s.contentNewsJSON(r), err
	}
	r, err := q.GetCollectionItem(ctx, store.GetCollectionItemParams{Collection: name, ID: id})
	if isNoRows(err) {
		return nil, nil
	}
	return contentObj(r.Data), err
}

// contentCheckItem: Regeln je Sammlung (wie die Mock-API). base = bestehender Eintrag + Änderungen; clean darf ergänzt werden.
func (s *Server) contentCheckItem(ctx context.Context, q *store.Queries, name string, base, clean map[string]any, id string) error {
	switch name {
	case "courses":
		start, end := contentStr(base, "start"), contentStr(base, "end")
		if end == "" {
			// Ende leer: Start + 1 Stunde (höchstens 23:59)
			t, _ := parseClock(start, "Start")
			min := t.Microseconds / 60e6
			if min+60 > 23*60+59 {
				return Fail(400, "Das Ende muss nach dem Start liegen.")
			}
			clean["end"] = clockStr(pgtype.Time{Microseconds: (min + 60) * 60 * 1e6, Valid: true})
		} else {
			a, _ := parseClock(start, "Start")
			b, _ := parseClock(end, "Ende")
			if b.Microseconds <= a.Microseconds {
				return Fail(400, "Das Ende muss nach dem Start liegen.")
			}
		}
	case "posts":
		slug := contentSlugify(contentStr(base, "slug"))
		if slug == "" {
			slug = contentSlugify(contentStr(base, "title"))
		}
		if slug == "" {
			return Fail(400, "Bitte gib einen Titel oder URL-Slug an.")
		}
		root := slug
		for n := 2; ; n++ {
			taken, err := q.PostSlugTaken(ctx, store.PostSlugTakenParams{Slug: slug, ExceptID: id})
			if err != nil {
				return err
			}
			if !taken {
				break
			}
			slug = root + "-" + strconv.Itoa(n)
		}
		clean["slug"] = slug
	case "news":
		switch contentStr(base, "audience") {
		case "group":
			if len(contentStrings(base["groups"])) == 0 {
				return Fail(400, "Bitte gib mindestens eine Gruppe als Zielgruppe an.")
			}
		case "members":
			ids := contentStrings(base["memberIds"])
			if len(ids) == 0 {
				return Fail(400, "Bitte wähle mindestens ein Mitglied als Zielgruppe.")
			}
			n, err := q.CountMembersByIDs(ctx, ids)
			if err != nil {
				return err
			}
			if int(n) != len(uniqueStrings(ids)) {
				return Fail(400, "Ein gewähltes Mitglied gibt es nicht (mehr).")
			}
		}
	case "events":
		if contentNum(base, "booked") > contentNum(base, "spots") {
			return Fail(400, "Es können nicht mehr Personen angemeldet sein als Plätze vorhanden sind.")
		}
	case "challenges":
		entries, _ := base["entries"].([]any)
		for _, e := range entries {
			if m, ok := e.(map[string]any); ok && contentNum(m, "value") < 0 {
				return Fail(400, "Ergebnisse dürfen nicht negativ sein.")
			}
		}
	}
	return nil
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// contentPersist schreibt den fertigen Eintrag (API-Format) und liefert ihn zurück.
func (s *Server) contentPersist(ctx context.Context, q *store.Queries, name, id string, item map[string]any, create bool) (map[string]any, error) {
	switch name {
	case "courses":
		start, _ := parseClock(contentStr(item, "start"), "Start")
		var end pgtype.Time
		if e := contentStr(item, "end"); e != "" {
			end, _ = parseClock(e, "Ende")
		}
		arg := store.InsertCourseParams{
			ID: id, Day: int16(contentNum(item, "day")), StartTime: start, EndTime: end, Title: contentStr(item, "title"),
			Trainer: contentStr(item, "trainer"), Category: contentStr(item, "category"), Spots: int32(contentNum(item, "spots")),
		}
		al, _ := item["allowed"].(map[string]any)
		arg.AllowedTariffs, arg.AllowedGroups, arg.AllowedMemberIds = contentStrings(al["tariffs"]), contentStrings(al["groups"]), contentStrings(al["memberIds"])
		if create {
			r, err := q.InsertCourse(ctx, arg)
			return contentCourseJSON(r, false), err
		}
		r, err := q.UpdateCourse(ctx, store.UpdateCourseParams{
			ID: id, Day: arg.Day, StartTime: arg.StartTime, EndTime: arg.EndTime, Title: arg.Title, Trainer: arg.Trainer,
			Category: arg.Category, Spots: arg.Spots, AllowedTariffs: arg.AllowedTariffs, AllowedGroups: arg.AllowedGroups,
			AllowedMemberIds: arg.AllowedMemberIds,
		})
		return contentCourseJSON(r, false), err
	case "products":
		price := pgNum(math.Round(contentNum(item, "price")*100) / 100)
		arg := store.InsertProductParams{
			ID: id, Name: contentStr(item, "name"), Category: contentStr(item, "category"), Price: price, Unit: contentStr(item, "unit"),
			Image: contentStr(item, "image"), Description: contentStr(item, "desc"), Variants: contentStr(item, "variants"),
			Badge: contentStr(item, "badge"), Active: item["active"] == true, SoldOut: item["soldOut"] == true,
		}
		if create {
			r, err := q.InsertProduct(ctx, arg)
			return contentProductJSON(r, false), err
		}
		r, err := q.UpdateProduct(ctx, store.UpdateProductParams{
			ID: id, Name: arg.Name, Category: arg.Category, Price: arg.Price, Unit: arg.Unit, Image: arg.Image,
			Description: arg.Description, Variants: arg.Variants, Badge: arg.Badge, Active: arg.Active, SoldOut: arg.SoldOut,
		})
		return contentProductJSON(r, false), err
	case "news":
		at, err := time.ParseInLocation(contentNewsLayout, contentStr(item, "publishAt"), s.loc)
		if err != nil {
			return nil, Fail(400, "„Veröffentlichen ab“: bitte Datum und Uhrzeit angeben.")
		}
		aud := contentStr(item, "audience")
		groups, members := contentStrings(item["groups"]), contentStrings(item["memberIds"])
		if aud != "group" {
			groups = []string{}
		}
		if aud != "members" {
			members = []string{}
		}
		arg := store.InsertNewsParams{
			ID: id, Title: contentStr(item, "title"), Text: contentStr(item, "text"), Image: contentStr(item, "image"),
			Link: contentStr(item, "link"), PublishAt: pgTS(at), Audience: aud, Groups: groups, MemberIds: uniqueStrings(members),
		}
		if create {
			r, err := q.InsertNews(ctx, arg)
			return s.contentNewsJSON(r), err
		}
		r, err := q.UpdateNews(ctx, store.UpdateNewsParams{
			ID: id, Title: arg.Title, Text: arg.Text, Image: arg.Image, Link: arg.Link, PublishAt: arg.PublishAt,
			Audience: arg.Audience, Groups: arg.Groups, MemberIds: arg.MemberIds,
		})
		return s.contentNewsJSON(r), err
	}
	item["id"] = id
	raw, err := json.Marshal(item)
	if err != nil {
		return nil, err
	}
	if create {
		r, err := q.InsertCollectionItem(ctx, store.InsertCollectionItemParams{Collection: name, ID: id, Data: raw})
		return contentObj(r.Data), err
	}
	r, err := q.UpdateCollectionItem(ctx, store.UpdateCollectionItemParams{Collection: name, ID: id, Data: raw})
	return contentObj(r.Data), err
}

// SaveCollectionItem: POST /api/admin/collections/{name} (ohne id anlegen, mit id ändern)
func (h *handlers) SaveCollectionItem(ctx context.Context, req apigen.SaveCollectionItemRequestObject) (apigen.SaveCollectionItemResponseObject, error) {
	name := string(req.Name)
	def, known := contentCollections[name]
	p := def.perm
	if !known {
		p = permStaff
	}
	a, err := h.s.requireAdmin(ctx, p)
	if err != nil {
		return nil, err
	}
	if !known {
		return nil, Fail(404, "Unbekannte Sammlung.")
	}
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	body := map[string]any(*req.Body)
	var out []byte
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if err := q.ContentLock(ctx, "content:"+name); err != nil {
			return err
		}
		id, _ := body["id"].(string)
		var existing map[string]any
		if id != "" {
			if existing, err = h.s.contentLoadItem(ctx, q, name, id); err != nil {
				return err
			}
			if existing == nil {
				return Fail(404, "Eintrag nicht gefunden.")
			}
		} else if body["id"] != nil {
			return Fail(400, "Ungültige Anfrage.")
		}
		create := existing == nil
		clean, err := contentSanitize(def.fields, body, create)
		if err != nil {
			return err
		}
		base := map[string]any{}
		for k, v := range existing {
			base[k] = v
		}
		for k, v := range clean {
			base[k] = v
		}
		if create {
			if id, err = h.s.contentNewItemID(name, def); err != nil {
				return err
			}
		}
		if err := h.s.contentCheckItem(ctx, q, name, base, clean, id); err != nil {
			return err
		}
		item := map[string]any{}
		for k, v := range existing {
			item[k] = v
		}
		for k, v := range clean {
			item[k] = v
		}
		saved, err := h.s.contentPersist(ctx, q, name, id, item, create)
		if err != nil {
			if isUniqueViolation(err) {
				return Fail(409, "Dieser Eintrag existiert bereits.")
			}
			return err
		}
		if err := h.s.audit(ctx, q, adminActor(a), "content.collection_save", "collection:"+name, id,
			map[string]any{"fields": contentKeys(clean), "created": create}); err != nil {
			return err
		}
		out, err = json.Marshal(map[string]any{"item": saved})
		return err
	})
	if err != nil {
		return nil, err
	}
	return contentJSON(out), nil
}

// contentNewItemID: Tabellen vergeben die ID selbst (leer), JSONB-Sammlungen bekommen Präfix + Zufall.
func (s *Server) contentNewItemID(name string, def contentCollection) (string, error) {
	if def.prefix == "" || name == "courses" {
		return "", nil
	}
	return contentNewID(def.prefix)
}

// DeleteCollectionItem: DELETE /api/admin/collections/{name}/{id}
func (h *handlers) DeleteCollectionItem(ctx context.Context, req apigen.DeleteCollectionItemRequestObject) (apigen.DeleteCollectionItemResponseObject, error) {
	name := string(req.Name)
	def, known := contentCollections[name]
	p := def.perm
	if !known {
		p = permStaff
	}
	a, err := h.s.requireAdmin(ctx, p)
	if err != nil {
		return nil, err
	}
	if !known {
		return nil, Fail(404, "Unbekannte Sammlung.")
	}
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if err := q.ContentLock(ctx, "content:"+name); err != nil {
			return err
		}
		var n int64
		var err error
		switch name {
		case "courses":
			if _, err := q.GetCourse(ctx, req.Id); err != nil {
				if isNoRows(err) {
					return Fail(404, "Eintrag nicht gefunden.")
				}
				return err
			}
			has, err := q.CourseHasFutureBookings(ctx, store.CourseHasFutureBookingsParams{CourseID: req.Id, Date: pgDate(h.s.today())})
			if err != nil {
				return err
			}
			if has {
				return Fail(409, "Für diesen Kurs gibt es noch Buchungen. Bitte storniere sie zuerst im Bereich Kurse & Buchungen.")
			}
			n, err = q.DeleteCourse(ctx, req.Id)
		case "products":
			n, err = q.DeleteProduct(ctx, req.Id)
		case "news":
			n, err = q.DeleteNews(ctx, req.Id)
		default:
			n, err = q.DeleteCollectionItem(ctx, store.DeleteCollectionItemParams{Collection: name, ID: req.Id})
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return Fail(404, "Eintrag nicht gefunden.")
		}
		return h.s.audit(ctx, q, adminActor(a), "content.collection_delete", "collection:"+name, req.Id, nil)
	})
	if err != nil {
		return nil, err
	}
	return apigen.DeleteCollectionItem200JSONResponse{OkJSONResponse: apigen.OkJSONResponse{Ok: true}}, nil
}
