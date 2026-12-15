package seed

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"mpt/api/internal/store"
)

// seedContent importiert web/data/site.json: Einstellungen und Formulare → site_settings, Seiten → pages,
// Kurse/Produkte/News → Tabellen, übrige Sammlungen → collection_items. IDs bleiben wie im JSON.
func seedContent(ctx context.Context, _ pgx.Tx, q *store.Queries, opt Options) error {
	raw, err := os.ReadFile(opt.SitePath)
	if err != nil {
		return err
	}
	var site struct {
		Version     int32                        `json:"version"`
		Settings    json.RawMessage              `json:"settings"`
		Forms       json.RawMessage              `json:"forms"`
		Pages       []seedPage                   `json:"pages"`
		Collections map[string][]json.RawMessage `json:"collections"`
	}
	if err := json.Unmarshal(raw, &site); err != nil {
		return fmt.Errorf("%s: %w", opt.SitePath, err)
	}
	if site.Version == 0 {
		site.Version = 1
	}
	if len(site.Forms) == 0 {
		site.Forms = json.RawMessage(`[]`)
	}
	if err := q.UpsertSiteDoc(ctx, store.UpsertSiteDocParams{Settings: site.Settings, Forms: site.Forms, Version: site.Version}); err != nil {
		return err
	}

	for i, p := range site.Pages {
		if len(p.Seo) == 0 {
			p.Seo = json.RawMessage(`{}`)
		}
		if len(p.Blocks) == 0 {
			p.Blocks = json.RawMessage(`[]`)
		}
		if err := q.InsertPage(ctx, store.InsertPageParams{ID: p.ID, Slug: p.Slug, Title: p.Title, Nav: p.Nav, Seo: p.Seo, Blocks: p.Blocks, Sort: int32(i + 1)}); err != nil {
			return fmt.Errorf("seite %s: %w", p.ID, err)
		}
	}

	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		return err
	}
	for name, items := range site.Collections {
		for i, it := range items {
			sort := int32(i + 1)
			var err error
			switch name {
			case "courses":
				err = seedCourse(ctx, q, it, sort)
			case "products":
				err = seedProduct(ctx, q, it, sort)
			case "news":
				err = seedNews(ctx, q, it, loc)
			case "team", "reviews", "stories", "posts", "events", "challenges":
				var head struct {
					ID string `json:"id"`
				}
				if err = json.Unmarshal(it, &head); err == nil {
					_, err = q.InsertCollectionItem(ctx, store.InsertCollectionItemParams{Collection: name, ID: head.ID, Data: it, Sort: &sort})
				}
			default:
				err = fmt.Errorf("unbekannte Sammlung %q", name)
			}
			if err != nil {
				return fmt.Errorf("%s[%d]: %w", name, i, err)
			}
		}
	}
	return nil
}

type seedPage struct {
	ID     string          `json:"id"`
	Slug   string          `json:"slug"`
	Title  string          `json:"title"`
	Nav    bool            `json:"nav"`
	Seo    json.RawMessage `json:"seo"`
	Blocks json.RawMessage `json:"blocks"`
}

// seedClock: "HH:MM" → time.
func seedClock(v string) (pgtype.Time, error) {
	var h, m int
	if len(v) != 5 || v[2] != ':' {
		return pgtype.Time{}, fmt.Errorf("ungültige Uhrzeit %q", v)
	}
	if _, err := fmt.Sscanf(v, "%d:%d", &h, &m); err != nil {
		return pgtype.Time{}, fmt.Errorf("ungültige Uhrzeit %q", v)
	}
	return pgtype.Time{Microseconds: int64(h*60+m) * 60 * 1e6, Valid: true}, nil
}

func seedCourse(ctx context.Context, q *store.Queries, raw json.RawMessage, sort int32) error {
	var c struct {
		ID       string  `json:"id"`
		Day      int16   `json:"day"`
		Start    string  `json:"start"`
		End      *string `json:"end"`
		Title    string  `json:"title"`
		Trainer  string  `json:"trainer"`
		Category string  `json:"category"`
		Spots    int32   `json:"spots"`
		Allowed  struct {
			Tariffs   []string `json:"tariffs"`
			Groups    []string `json:"groups"`
			MemberIDs []string `json:"memberIds"`
		} `json:"allowed"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return err
	}
	start, err := seedClock(c.Start)
	if err != nil {
		return err
	}
	var end pgtype.Time
	if c.End != nil && *c.End != "" {
		if end, err = seedClock(*c.End); err != nil {
			return err
		}
	}
	nz := func(s []string) []string {
		if s == nil {
			return []string{}
		}
		return s
	}
	_, err = q.InsertCourse(ctx, store.InsertCourseParams{
		ID: c.ID, Day: c.Day, StartTime: start, EndTime: end, Title: c.Title, Trainer: c.Trainer, Category: c.Category, Spots: c.Spots,
		AllowedTariffs: nz(c.Allowed.Tariffs), AllowedGroups: nz(c.Allowed.Groups), AllowedMemberIds: nz(c.Allowed.MemberIDs), Sort: &sort,
	})
	return err
}

func seedProduct(ctx context.Context, q *store.Queries, raw json.RawMessage, sort int32) error {
	var p struct {
		ID       string      `json:"id"`
		Name     string      `json:"name"`
		Category string      `json:"category"`
		Price    json.Number `json:"price"`
		Unit     string      `json:"unit"`
		Image    string      `json:"image"`
		Desc     string      `json:"desc"`
		Variants string      `json:"variants"`
		Badge    string      `json:"badge"`
		Active   *bool       `json:"active"`
		SoldOut  bool        `json:"soldOut"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	var price pgtype.Numeric
	if err := price.Scan(p.Price.String()); err != nil {
		return err
	}
	active := p.Active == nil || *p.Active
	_, err := q.InsertProduct(ctx, store.InsertProductParams{
		ID: p.ID, Name: p.Name, Category: p.Category, Price: price, Unit: p.Unit, Image: p.Image, Description: p.Desc,
		Variants: p.Variants, Badge: p.Badge, Active: active, SoldOut: p.SoldOut, Sort: &sort,
	})
	return err
}

func seedNews(ctx context.Context, q *store.Queries, raw json.RawMessage, loc *time.Location) error {
	var n struct {
		ID        string   `json:"id"`
		Title     string   `json:"title"`
		Text      string   `json:"text"`
		Image     string   `json:"image"`
		Link      string   `json:"link"`
		PublishAt string   `json:"publishAt"`
		Audience  string   `json:"audience"`
		Groups    []string `json:"groups"`
		MemberIDs []string `json:"memberIds"`
	}
	if err := json.Unmarshal(raw, &n); err != nil {
		return err
	}
	at, err := time.ParseInLocation("2006-01-02T15:04", strings.TrimSpace(n.PublishAt), loc)
	if err != nil {
		return fmt.Errorf("publishAt %q: %w", n.PublishAt, err)
	}
	if n.Audience == "" {
		n.Audience = "all"
	}
	if n.Groups == nil {
		n.Groups = []string{}
	}
	if n.MemberIDs == nil {
		n.MemberIDs = []string{}
	}
	_, err = q.InsertNews(ctx, store.InsertNewsParams{
		ID: n.ID, Title: n.Title, Text: n.Text, Image: n.Image, Link: n.Link,
		PublishAt: pgtype.Timestamptz{Time: at, Valid: true}, Audience: n.Audience, Groups: n.Groups, MemberIds: n.MemberIDs,
	})
	return err
}
