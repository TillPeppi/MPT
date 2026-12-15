package httpapi

// Website-Inhalte lesen: DB → SiteData (JSON-Form wie web/data/site.json).
// Kurse, Produkte und News kommen aus Tabellen, der Rest aus JSONB. Öffentlich (GET /api/site) fehlen Entwürfe,
// zukünftige Beiträge, News, Preise, inaktive Produkte und interne Felder (Empfänger-Adressen, Auto-Antworten,
// Kunden-IDs der Kursbeschränkung).

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

// contentJSON ist eine fertig serialisierte JSON-Antwort (200) für die Inhalts-Endpunkte.
// So bleibt die Form exakt die der Mock-API, ohne Umweg über typisierte Strukturen.
type contentJSON []byte

func (c contentJSON) write(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(c)
	return err
}

// VisitGetSiteResponse implementiert apigen.GetSiteResponseObject.
func (c contentJSON) VisitGetSiteResponse(w http.ResponseWriter) error { return c.write(w) }

// VisitGetAdminSiteResponse implementiert apigen.GetAdminSiteResponseObject.
func (c contentJSON) VisitGetAdminSiteResponse(w http.ResponseWriter) error { return c.write(w) }

// VisitUpdatePageBlockResponse implementiert apigen.UpdatePageBlockResponseObject.
func (c contentJSON) VisitUpdatePageBlockResponse(w http.ResponseWriter) error { return c.write(w) }

// VisitUpdatePageSeoResponse implementiert apigen.UpdatePageSeoResponseObject.
func (c contentJSON) VisitUpdatePageSeoResponse(w http.ResponseWriter) error { return c.write(w) }

// VisitSaveCollectionItemResponse implementiert apigen.SaveCollectionItemResponseObject.
func (c contentJSON) VisitSaveCollectionItemResponse(w http.ResponseWriter) error { return c.write(w) }

var (
	_ apigen.GetSiteResponseObject            = contentJSON(nil)
	_ apigen.GetAdminSiteResponseObject       = contentJSON(nil)
	_ apigen.UpdatePageBlockResponseObject    = contentJSON(nil)
	_ apigen.UpdatePageSeoResponseObject      = contentJSON(nil)
	_ apigen.SaveCollectionItemResponseObject = contentJSON(nil)
)

const contentNewsLayout = "2006-01-02T15:04"

// contentFloat: numeric → float64 (NULL → 0).
func contentFloat(n pgtype.Numeric) float64 {
	f, err := n.Float64Value()
	if err != nil || !f.Valid {
		return 0
	}
	return f.Float64
}

func contentObj(raw []byte) map[string]any {
	m := map[string]any{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &m)
	}
	if m == nil {
		m = map[string]any{}
	}
	return m
}

func contentArr(raw []byte) []any {
	a := []any{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &a)
	}
	if a == nil {
		a = []any{}
	}
	return a
}

func strSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// contentCourseJSON: Kurs im Format von site.json (booked ist nur Fallback ohne Server, die Belegung kommt aus /slots).
func contentCourseJSON(c store.Course, public bool) map[string]any {
	memberIDs := strSlice(c.AllowedMemberIds)
	if public && len(memberIDs) > 0 {
		// Kunden-IDs nie öffentlich; der Platzhalter zeigt dem Frontend nur „beschränkt“.
		memberIDs = []string{"*"}
	}
	out := map[string]any{
		"id": c.ID, "day": c.Day, "start": clockStr(c.StartTime), "title": c.Title, "trainer": c.Trainer,
		"category": c.Category, "spots": c.Spots, "booked": 0,
		"allowed": map[string]any{"tariffs": strSlice(c.AllowedTariffs), "groups": strSlice(c.AllowedGroups), "memberIds": memberIDs},
	}
	if c.EndTime.Valid {
		out["end"] = clockStr(c.EndTime)
	}
	return out
}

func contentProductJSON(p store.Product, public bool) map[string]any {
	out := map[string]any{
		"id": p.ID, "name": p.Name, "category": p.Category, "unit": p.Unit, "image": p.Image, "desc": p.Description,
		"variants": p.Variants, "badge": p.Badge, "active": p.Active, "soldOut": p.SoldOut,
	}
	if !public {
		out["price"] = contentFloat(p.Price)
	}
	return out
}

func (s *Server) contentNewsJSON(n store.News) map[string]any {
	return map[string]any{
		"id": n.ID, "title": n.Title, "text": n.Text, "image": n.Image, "link": n.Link,
		"publishAt": n.PublishAt.Time.In(s.loc).Format(contentNewsLayout),
		"audience":  n.Audience, "groups": strSlice(n.Groups), "memberIds": strSlice(n.MemberIds),
	}
}

// contentPostVisible: veröffentlicht und Datum erreicht.
func contentPostVisible(data map[string]any, today string) bool {
	status, _ := data["status"].(string)
	date, _ := data["date"].(string)
	return status != "draft" && date <= today
}

// contentSiteJSON baut SiteData (admin) bzw. PublicSiteData (öffentlich) als JSON.
func (s *Server) contentSiteJSON(ctx context.Context, q *store.Queries, public bool) ([]byte, error) {
	settings, forms, version := map[string]any{}, []any{}, int32(1)
	doc, err := q.GetSiteDoc(ctx)
	switch {
	case isNoRows(err):
	case err != nil:
		return nil, err
	default:
		settings, forms, version = contentObj(doc.Settings), contentArr(doc.Forms), doc.Version
	}

	if public {
		for _, sec := range []string{"booking", "shop"} {
			if m, ok := settings[sec].(map[string]any); ok {
				delete(m, "recipients")
			}
		}
		for _, f := range forms {
			if m, ok := f.(map[string]any); ok {
				delete(m, "recipients")
				delete(m, "autoReply")
			}
		}
	}

	pageRows, err := q.ListPages(ctx)
	if err != nil {
		return nil, err
	}
	pages := make([]map[string]any, 0, len(pageRows))
	for _, p := range pageRows {
		pages = append(pages, contentPageJSON(p))
	}

	cols := map[string]any{}
	courses, err := q.ListCourses(ctx)
	if err != nil {
		return nil, err
	}
	cl := make([]map[string]any, 0, len(courses))
	for _, c := range courses {
		cl = append(cl, contentCourseJSON(c, public))
	}
	cols["courses"] = cl

	products, err := q.ListProducts(ctx)
	if err != nil {
		return nil, err
	}
	pl := make([]map[string]any, 0, len(products))
	for _, p := range products {
		if public && !p.Active {
			continue
		}
		pl = append(pl, contentProductJSON(p, public))
	}
	cols["products"] = pl

	if !public {
		news, err := q.ListNews(ctx)
		if err != nil {
			return nil, err
		}
		nl := make([]map[string]any, 0, len(news))
		for _, n := range news {
			nl = append(nl, s.contentNewsJSON(n))
		}
		cols["news"] = nl
	}

	for name := range contentCollections {
		if name == "courses" || name == "products" || name == "news" {
			continue
		}
		cols[name] = []any{}
	}
	items, err := q.ListCollectionItems(ctx)
	if err != nil {
		return nil, err
	}
	today := s.today().Format(time.DateOnly)
	for _, it := range items {
		data := contentObj(it.Data)
		if public && it.Collection == "posts" && !contentPostVisible(data, today) {
			continue
		}
		cols[it.Collection] = append(cols[it.Collection].([]any), data)
	}

	return json.Marshal(map[string]any{
		"version": version, "settings": settings, "forms": forms, "pages": pages, "collections": cols,
	})
}

func contentPageJSON(p store.Page) map[string]any {
	return map[string]any{
		"id": p.ID, "slug": p.Slug, "title": p.Title, "nav": p.Nav,
		"seo": json.RawMessage(p.Seo), "blocks": json.RawMessage(p.Blocks),
	}
}

// GetSite: GET /api/site (öffentlich)
func (h *handlers) GetSite(ctx context.Context, _ apigen.GetSiteRequestObject) (apigen.GetSiteResponseObject, error) {
	b, err := h.s.contentSiteJSON(ctx, h.s.q, true)
	if err != nil {
		return nil, err
	}
	return contentJSON(b), nil
}

// GetAdminSite: GET /api/admin/site (jedes Admin-Konto; wie die Mock-API liefert es alles inkl. Entwürfen, Preisen, News)
func (h *handlers) GetAdminSite(ctx context.Context, _ apigen.GetAdminSiteRequestObject) (apigen.GetAdminSiteResponseObject, error) {
	if _, err := h.s.requireAdmin(ctx, permStaff); err != nil {
		return nil, err
	}
	b, err := h.s.contentSiteJSON(ctx, h.s.q, false)
	if err != nil {
		return nil, err
	}
	return contentJSON(b), nil
}
