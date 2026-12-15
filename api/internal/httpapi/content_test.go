package httpapi

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// contentFixture legt Einstellungen, eine Seite und ein paar Inhalte an.
func contentFixture(t *testing.T, env *testEnv) {
	t.Helper()
	env.exec(t, `INSERT INTO site_settings (id, settings, forms, version) VALUES (1, $1, $2, 1)`,
		`{"name":"Studio","short":"MPT","booking":{"recipients":"intern@example.de","cancelHours":12},"shop":{"recipients":"shop-intern@example.de"},"hours":{"week":{},"note":"","exceptions":[]}}`,
		`[{"id":"allgemein","name":"Allgemein","recipients":"intern@example.de","autoReply":"Danke","fields":{"phone":true},"subjects":[]}]`)
	env.exec(t, `INSERT INTO pages (id, slug, title, nav, seo, blocks, sort) VALUES ('home', '', 'Start', false, '{}', $1, 1)`,
		`[{"id":"b-hero","type":"hero","variant":"x","props":{"title":"Hallo","image":"/assets/a.jpg"}},{"id":"b-contact","type":"contact","variant":"x","props":{"formId":"allgemein"}}]`)
	env.exec(t, `INSERT INTO products (id, name, price, variants, active, sold_out, sort) VALUES
		('p1', 'Whey', 34.90, E'Schoko\nVanille', true, false, 1),
		('p2', 'Versteckt', 5, '', false, false, 2),
		('p3', 'Aus', 7, '', true, true, 3),
		('p4', 'Riegel', 2.50, '', true, false, 4)`)
	env.exec(t, `INSERT INTO news (id, title, text, publish_at) VALUES ('n1', 'Neuigkeit', 'Text', now())`)
	env.exec(t, `INSERT INTO collection_items (collection, id, data, sort) VALUES
		('posts', 'po1', '{"id":"po1","slug":"a","title":"Offen","status":"published","date":"2020-01-01"}', 1),
		('posts', 'po2', '{"id":"po2","slug":"b","title":"Entwurf","status":"draft","date":"2020-01-01"}', 2),
		('posts', 'po3', '{"id":"po3","slug":"c","title":"Zukunft","status":"published","date":"2999-01-01"}', 3),
		('team', 'tm1', '{"id":"tm1","name":"Marc"}', 1)`)
}

func TestContentPermissions(t *testing.T) {
	env := newEnv(t)
	contentFixture(t, env)
	trainer := env.admin(t, "trainer", roleTrainer)
	newsOnly := env.admin(t, "newsy", roleTrainer, "news")
	shopOnly := env.admin(t, "shoppy", roleTrainer, "shop")
	contentOnly := env.admin(t, "texty", roleTrainer, "content")
	owner := env.admin(t, "chef", roleOwner)
	member := env.member(t, "k@example.de")
	team := map[string]any{"name": "Neu", "role": "", "image": "", "fit": "contain", "focus": "20%", "bio": "", "tags": "", "hiring": false}
	prod := map[string]any{"name": "Neu", "category": "", "price": 5, "unit": "", "image": "", "desc": "", "variants": "", "badge": "", "active": true, "soldOut": false}
	news := map[string]any{"title": "T", "text": "X", "image": "", "link": "", "publishAt": "2026-01-01T08:00", "audience": "all", "groups": []any{}, "memberIds": []any{}}

	cases := []struct {
		name    string
		c       *client
		method  string
		path    string
		body    any
		want    int
		wantNot bool // erwartet "nicht 401/403"
	}{
		{"anonym Admin-Site", anon(), "GET", "/api/admin/site", nil, 401, false},
		{"Kunde Admin-Site", member, "GET", "/api/admin/site", nil, 401, false},
		{"Kunde Settings", member, "PUT", "/api/admin/settings/seo", map[string]any{}, 401, false},
		{"Trainer Team", trainer, "POST", "/api/admin/collections/team", team, 403, false},
		{"Trainer Settings", trainer, "PUT", "/api/admin/settings/seo", map[string]any{}, 403, false},
		{"Trainer Block", trainer, "PUT", "/api/admin/pages/home/blocks/b-hero", map[string]any{"hidden": true}, 403, false},
		{"Trainer Seo", trainer, "PUT", "/api/admin/pages/home/seo", map[string]any{"title": "x"}, 403, false},
		{"Trainer Löschen", trainer, "DELETE", "/api/admin/collections/team/tm1", nil, 403, false},
		{"Trainer Produkt", trainer, "POST", "/api/admin/collections/products", prod, 403, false},
		{"Trainer News", trainer, "POST", "/api/admin/collections/news", news, 403, false},
		{"Trainer Orders", trainer, "GET", "/api/admin/orders", nil, 403, false},
		{"Trainer Order ändern", trainer, "PATCH", "/api/admin/orders/x", map[string]any{"status": "bereit"}, 403, false},
		{"Trainer darf Site lesen", trainer, "GET", "/api/admin/site", nil, 200, false},
		{"News-Recht Team", newsOnly, "POST", "/api/admin/collections/team", team, 403, false},
		{"News-Recht Produkt", newsOnly, "POST", "/api/admin/collections/products", prod, 403, false},
		{"News-Recht News", newsOnly, "POST", "/api/admin/collections/news", news, 200, false},
		{"Shop-Recht Produkt", shopOnly, "POST", "/api/admin/collections/products", prod, 200, false},
		{"Shop-Recht Team", shopOnly, "POST", "/api/admin/collections/team", team, 403, false},
		{"Shop-Recht Orders", shopOnly, "GET", "/api/admin/orders", nil, 200, false},
		{"Content-Recht Orders", contentOnly, "GET", "/api/admin/orders", nil, 403, false},
		{"Content-Recht Produkt", contentOnly, "POST", "/api/admin/collections/products", prod, 403, false},
		{"Content-Recht Team", contentOnly, "POST", "/api/admin/collections/team", team, 200, false},
		{"Owner Team", owner, "POST", "/api/admin/collections/team", team, 200, false},
		{"unbekannte Sammlung", owner, "POST", "/api/admin/collections/gibtsnicht", team, 404, false},
		{"Kunde Shop-Admin", member, "GET", "/api/admin/orders", nil, 401, false},
		{"anonym Kunden-Shop", anon(), "GET", "/api/member/shop", nil, 401, false},
		{"anonym Bestellung", anon(), "POST", "/api/order", map[string]any{"consent": true, "items": []any{map[string]any{"productId": "p1", "qty": 1, "variant": "Schoko"}}}, 401, false},
		{"Admin ist kein Kunde", owner, "GET", "/api/member/orders", nil, 401, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, body := env.do(t, tc.c, tc.method, tc.path, tc.body)
			if code != tc.want {
				t.Fatalf("erwartet %d, bekam %d: %v", tc.want, code, body)
			}
		})
	}
}

func TestContentPublicSiteHidesInternals(t *testing.T) {
	env := newEnv(t)
	contentFixture(t, env)
	code, raw := env.doRaw(t, anon(), "GET", "/api/site", nil, nil)
	if code != 200 {
		t.Fatalf("site: %d %s", code, raw)
	}
	s := string(raw)
	for _, bad := range []string{"intern@example.de", "shop-intern", "autoReply", "Entwurf", "Zukunft", "Versteckt", "Neuigkeit", `"price"`, `"news"`} {
		if strings.Contains(s, bad) {
			t.Errorf("öffentliche Site enthält %q", bad)
		}
	}
	var site struct {
		Pages       []map[string]any `json:"pages"`
		Collections map[string][]map[string]any
		Settings    map[string]any `json:"settings"`
	}
	_ = json.Unmarshal(raw, &site.Collections)
	var full map[string]json.RawMessage
	_ = json.Unmarshal(raw, &full)
	var cols map[string][]map[string]any
	_ = json.Unmarshal(full["collections"], &cols)
	if len(cols["posts"]) != 1 || cols["posts"][0]["title"] != "Offen" {
		t.Errorf("posts: %v", cols["posts"])
	}
	if len(cols["products"]) != 3 {
		t.Errorf("products: %v", cols["products"])
	}
	for _, name := range []string{"courses", "team", "reviews", "stories", "events", "challenges", "products", "posts"} {
		if cols[name] == nil {
			t.Errorf("Sammlung %s fehlt", name)
		}
	}

	// Admin sieht alles
	owner := env.admin(t, "chef", roleOwner)
	code, raw = env.doRaw(t, owner, "GET", "/api/admin/site", nil, nil)
	s = string(raw)
	if code != 200 {
		t.Fatal(code)
	}
	for _, want := range []string{"intern@example.de", "Entwurf", "Zukunft", "Versteckt", "Neuigkeit", `"price":34.9`, `"news"`} {
		if !strings.Contains(s, want) {
			t.Errorf("Admin-Site enthält %q nicht", want)
		}
	}
}

func TestContentSaveCollections(t *testing.T) {
	env := newEnv(t)
	contentFixture(t, env)
	owner := env.admin(t, "chef", roleOwner)

	// Neu: unbekannte Felder werden verworfen, ID vergibt der Server
	team := map[string]any{"name": "Anna", "role": "Trainerin", "image": "/uploads/x.jpg", "fit": "cover", "focus": "50%", "bio": "", "tags": "", "hiring": false,
		"evil": "<script>", "id": nil}
	delete(team, "id")
	code, b := env.do(t, owner, "POST", "/api/admin/collections/team", team)
	item, _ := b["item"].(map[string]any)
	if code != 200 || item == nil || item["id"] == "" || item["evil"] != nil || item["name"] != "Anna" {
		t.Fatalf("anlegen: %d %v", code, b)
	}
	id := item["id"].(string)
	// Ändern: nur gesendete Felder, Rest bleibt
	code, b = env.do(t, owner, "POST", "/api/admin/collections/team", map[string]any{"id": id, "role": "Chefin"})
	item, _ = b["item"].(map[string]any)
	if code != 200 || item["role"] != "Chefin" || item["name"] != "Anna" {
		t.Fatalf("ändern: %d %v", code, b)
	}
	// Fremde/unbekannte ID → 404 (keine Wunsch-IDs)
	if code, _ := env.do(t, owner, "POST", "/api/admin/collections/team", map[string]any{"id": "zzz", "name": "x"}); code != 404 {
		t.Fatalf("unbekannte id: %d", code)
	}
	// Pflichtfeld, Bild-Pfad, Länge
	if code, _ := env.do(t, owner, "POST", "/api/admin/collections/team", map[string]any{"name": "", "role": "", "image": "", "fit": "cover", "focus": "50%", "bio": "", "tags": "", "hiring": false}); code != 400 {
		t.Fatalf("Pflichtfeld: %d", code)
	}
	if code, _ := env.do(t, owner, "POST", "/api/admin/collections/team", map[string]any{"id": id, "image": "javascript:alert(1)"}); code != 400 {
		t.Fatalf("Bild: %d", code)
	}
	if code, _ := env.do(t, owner, "POST", "/api/admin/collections/team", map[string]any{"id": id, "image": "/uploads/../../etc/passwd"}); code != 400 {
		t.Fatalf("Bild Traversal: %d", code)
	}
	if code, _ := env.do(t, owner, "POST", "/api/admin/collections/team", map[string]any{"id": id, "name": strings.Repeat("a", 300)}); code != 400 {
		t.Fatalf("Länge: %d", code)
	}

	// Blog: Slug aus Titel, Duplikate bekommen Suffix
	post := func(title string) map[string]any {
		_, b := env.do(t, owner, "POST", "/api/admin/collections/posts", map[string]any{"title": title, "slug": "", "status": "draft", "date": "2026-05-01",
			"cover": "", "excerpt": "", "body": "x", "tags": "", "readMin": 3, "seoTitle": "", "seoDesc": ""})
		it, _ := b["item"].(map[string]any)
		return it
	}
	p1, p2 := post("Größe & Kraft"), post("Größe & Kraft")
	if p1["slug"] != "groesse-kraft" || p2["slug"] != "groesse-kraft-2" {
		t.Fatalf("slugs: %v %v", p1["slug"], p2["slug"])
	}

	// Produkt: Preis gerundet, Grenzen
	prod := map[string]any{"name": "Neu", "category": "", "price": 12.345, "unit": "", "image": "", "desc": "", "variants": "", "badge": "", "active": true, "soldOut": false}
	code, b = env.do(t, owner, "POST", "/api/admin/collections/products", prod)
	item, _ = b["item"].(map[string]any)
	if code != 200 || item["price"] != 12.35 && item["price"] != 12.34 {
		t.Fatalf("produkt: %d %v", code, b)
	}
	prod["price"] = -1
	if code, _ := env.do(t, owner, "POST", "/api/admin/collections/products", prod); code != 400 {
		t.Fatalf("negativer Preis: %d", code)
	}

	// Event: mehr angemeldet als Plätze
	ev := map[string]any{"title": "E", "type": "Liga", "date": "2026-05-01", "time": "18:00", "desc": "", "price": "", "spots": 5, "booked": 6, "image": ""}
	if code, _ := env.do(t, owner, "POST", "/api/admin/collections/events", ev); code != 400 {
		t.Fatalf("event: %d", code)
	}

	// News: Zielgruppe
	n := map[string]any{"title": "T", "text": "X", "image": "", "link": "", "publishAt": "2026-01-01T08:00", "audience": "members", "groups": []any{}, "memberIds": []any{"gibtsnicht"}}
	if code, _ := env.do(t, owner, "POST", "/api/admin/collections/news", n); code != 400 {
		t.Fatalf("news member: %d", code)
	}
	n["audience"], n["memberIds"] = "group", []any{}
	if code, _ := env.do(t, owner, "POST", "/api/admin/collections/news", n); code != 400 {
		t.Fatalf("news group: %d", code)
	}
	n["audience"] = "all"
	code, b = env.do(t, owner, "POST", "/api/admin/collections/news", n)
	item, _ = b["item"].(map[string]any)
	if code != 200 || item["publishAt"] != "2026-01-01T08:00" {
		t.Fatalf("news: %d %v", code, b)
	}

	// Kurs: Ende leer → +1 Stunde; Ende vor Start → 400
	c := map[string]any{"title": "Kraft", "day": 1, "start": "16:00", "end": "", "trainer": "", "category": "Kraft", "spots": 6, "allowed": map[string]any{}}
	code, b = env.do(t, owner, "POST", "/api/admin/collections/courses", c)
	item, _ = b["item"].(map[string]any)
	if code != 200 || item["end"] != "17:00" || item["booked"] != 0.0 {
		t.Fatalf("kurs: %d %v", code, b)
	}
	cid := item["id"].(string)
	if code, _ := env.do(t, owner, "POST", "/api/admin/collections/courses", map[string]any{"id": cid, "end": "15:00"}); code != 400 {
		t.Fatalf("kurs ende: %d", code)
	}
	// Teil-Update (nur Titel) darf Wochentag und Plätze nicht auf 0 setzen
	code, b = env.do(t, owner, "POST", "/api/admin/collections/courses", map[string]any{"id": cid, "title": "Kraft 2"})
	item, _ = b["item"].(map[string]any)
	if code != 200 || item["title"] != "Kraft 2" || item["day"] != 1.0 || item["spots"] != 6.0 || item["start"] != "16:00" {
		t.Fatalf("kurs teil-update: %d %v", code, b)
	}
	// Löschen mit künftiger Buchung → 409, sonst ok, doppelt → 404
	tomorrow := env.clock.AddDate(0, 0, 1).Format(time.DateOnly)
	env.exec(t, `INSERT INTO bookings (course_id, date, start_time, title, name, status, booked_by) VALUES ($1, $2, '16:00', 'Kraft', 'X', 'booked', 'admin')`, cid, tomorrow)
	if code, _ := env.do(t, owner, "DELETE", "/api/admin/collections/courses/"+cid, nil); code != 409 {
		t.Fatalf("kurs löschen: %d", code)
	}
	env.exec(t, `DELETE FROM bookings`)
	if code, _ := env.do(t, owner, "DELETE", "/api/admin/collections/courses/"+cid, nil); code != 200 {
		t.Fatalf("kurs löschen 2: %d", code)
	}
	if code, _ := env.do(t, owner, "DELETE", "/api/admin/collections/courses/"+cid, nil); code != 404 {
		t.Fatalf("kurs löschen 3: %d", code)
	}
	var n2 int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_log WHERE action LIKE 'content.%'`).Scan(&n2)
	if n2 < 5 {
		t.Errorf("Protokolleinträge: %d", n2)
	}
}

func TestContentPageBlocksAndSeo(t *testing.T) {
	env := newEnv(t)
	contentFixture(t, env)
	owner := env.admin(t, "chef", roleOwner)
	code, b := env.do(t, owner, "PUT", "/api/admin/pages/home/blocks/b-hero", map[string]any{"props": map[string]any{"title": "Neu", "bogus": "x", "image": "/assets/b.jpg"}, "hidden": true})
	blk, _ := b["block"].(map[string]any)
	props, _ := blk["props"].(map[string]any)
	if code != 200 || props["title"] != "Neu" || props["bogus"] != nil || props["image"] != "/assets/b.jpg" || blk["hidden"] != true {
		t.Fatalf("block: %d %v", code, b)
	}
	if code, _ := env.do(t, owner, "PUT", "/api/admin/pages/home/blocks/b-hero", map[string]any{"props": map[string]any{"cta1Href": "javascript:alert(1)"}}); code != 400 {
		t.Fatalf("link: %d", code)
	}
	if code, _ := env.do(t, owner, "PUT", "/api/admin/pages/home/blocks/nope", map[string]any{"hidden": true}); code != 404 {
		t.Fatalf("block 404: %d", code)
	}
	if code, _ := env.do(t, owner, "PUT", "/api/admin/pages/nope/seo", map[string]any{"title": "x"}); code != 404 {
		t.Fatalf("seite 404: %d", code)
	}
	code, b = env.do(t, owner, "PUT", "/api/admin/pages/home/seo", map[string]any{"title": strings.Repeat("t", 100), "description": "D"})
	page, _ := b["page"].(map[string]any)
	seo, _ := page["seo"].(map[string]any)
	if code != 200 || len(seo["title"].(string)) != 70 || seo["description"] != "D" {
		t.Fatalf("seo: %d %v", code, b)
	}
}

func TestContentSettingsValidation(t *testing.T) {
	env := newEnv(t)
	contentFixture(t, env)
	owner := env.admin(t, "chef", roleOwner)
	put := func(section string, body any) (int, map[string]any) {
		return env.do(t, owner, "PUT", "/api/admin/settings/"+section, body)
	}
	version := func() int {
		var v int
		_ = env.pool.QueryRow(t.Context(), `SELECT version FROM site_settings`).Scan(&v)
		return v
	}
	form := func(id string) map[string]any {
		return map[string]any{"id": id, "name": "F", "recipients": "a@b.de", "subjects": []any{}, "fields": map[string]any{"phone": true},
			"submitLabel": "Ok", "successText": "Danke", "autoReply": ""}
	}

	bad := []struct {
		name, section string
		body          any
	}{
		{"unbekannter Bereich", "gibtsnicht", map[string]any{}},
		{"E-Mail ungültig", "studio", map[string]any{"settings": map[string]any{"contact": map[string]any{"email": "kein-mail"}}}},
		{"Name leer", "studio", map[string]any{"settings": map[string]any{"name": ""}}},
		{"Kurzname zu lang", "studio", map[string]any{"settings": map[string]any{"short": strings.Repeat("a", 13)}}},
		{"Link gefährlich", "studio", map[string]any{"settings": map[string]any{"social": map[string]any{"instagram": "javascript:alert(1)"}}}},
		{"Empfänger ungültig", "forms", map[string]any{"settings": map[string]any{"shop": map[string]any{"recipients": "a@b.de, x"}}}},
		{"Formular-ID doppelt", "forms", map[string]any{"forms": []any{form("a"), form("a")}}},
		{"Formular-ID ungültig", "forms", map[string]any{"forms": []any{form("A B")}}},
		{"Formular wird verwendet", "forms", map[string]any{"forms": []any{form("anderes")}}},
		{"Stornofrist negativ", "booking", map[string]any{"settings": map[string]any{"booking": map[string]any{"cancelHours": -1}}}},
		{"Serienlänge Text", "booking", map[string]any{"settings": map[string]any{"booking": map[string]any{"maxSeries": "viele"}}}},
		{"Termin-Dauer", "appointments", map[string]any{"settings": map[string]any{"appointments": map[string]any{"types": map[string]any{"pt": map[string]any{"label": "PT", "minutes": 5}}}}}},
		{"Skala", "recap", map[string]any{"settings": map[string]any{"recap": map[string]any{"scale": map[string]any{"min": 5, "max": 3}}}}},
		{"Recap-Gewichte null", "recap", map[string]any{"settings": map[string]any{"recap": map[string]any{"weights": map[string]any{"training": 0, "schlaf": 0, "ernaehrung": 0, "energie": 0}}}}},
		{"Check-up-ID", "checkup", map[string]any{"settings": map[string]any{"checkup": map[string]any{"points": []any{map[string]any{"id": "a-b", "label": "x", "group": ""}}}}}},
		{"Öffnungszeiten von>bis", "hours", map[string]any{"week": map[string]any{"1": []any{[]any{"18:00", "16:00"}}}}},
		{"Öffnungszeiten Format", "hours", map[string]any{"week": map[string]any{"1": []any{[]any{"25:00", "26:00"}}}}},
		{"Ausnahme ohne Zeit", "hours", map[string]any{"exceptions": []any{map[string]any{"date": "2026-12-24"}}}},
		{"Ausnahme Datum", "hours", map[string]any{"exceptions": []any{map[string]any{"date": "2026-02-31", "closed": true}}}},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			v := version()
			code, b := put(tc.section, tc.body)
			wantCode := 400
			if tc.section == "gibtsnicht" {
				wantCode = 404
			}
			if code != wantCode {
				t.Fatalf("erwartet %d, bekam %d: %v", wantCode, code, b)
			}
			if version() != v {
				t.Fatal("Version trotz Fehler erhöht")
			}
		})
	}

	v := version()
	code, b := put("studio", map[string]any{"settings": map[string]any{"name": "Neu", "tagline": "Slogan", "evil": "x"}})
	if code != 200 || b["ok"] != true || version() != v+1 {
		t.Fatalf("studio: %d %v v=%d", code, b, version())
	}
	code, b = put("hours", map[string]any{"week": map[string]any{"1": []any{[]any{"18:00", "20:00"}, []any{"09:00", "12:00"}}}, "note": "Hinweis",
		"exceptions": []any{map[string]any{"date": "2026-12-24", "closed": true, "note": "Heiligabend"}}})
	if code != 200 {
		t.Fatalf("hours: %d %v", code, b)
	}
	code, b = put("forms", map[string]any{"settings": map[string]any{"shop": map[string]any{"recipients": "x@y.de"}}, "forms": []any{form("allgemein")}})
	if code != 200 {
		t.Fatalf("forms: %d %v", code, b)
	}
	code, b = put("recap", map[string]any{"settings": map[string]any{"recap": map[string]any{"questions": []any{
		map[string]any{"id": "q1", "label": "Wie war's?", "type": "scale", "required": true, "score": "", "section": ""}}}}})
	if code != 200 {
		t.Fatalf("recap: %d %v", code, b)
	}

	// Gespeicherte Daten: neue Werte da, übrige Einstellungen unverändert, unbekannte Felder nicht gespeichert
	code, raw := env.doRaw(t, owner, "GET", "/api/admin/site", nil, nil)
	var site struct {
		Settings map[string]any   `json:"settings"`
		Forms    []map[string]any `json:"forms"`
	}
	_ = json.Unmarshal(raw, &site)
	if code != 200 || site.Settings["name"] != "Neu" || site.Settings["short"] != "MPT" || site.Settings["evil"] != nil {
		t.Fatalf("settings: %v", site.Settings)
	}
	hours := site.Settings["hours"].(map[string]any)
	mon := hours["week"].(map[string]any)["1"].([]any)
	if mon[0].([]any)[0] != "09:00" || hours["note"] != "Hinweis" {
		t.Fatalf("hours: %v", hours)
	}
	rq := site.Settings["recap"].(map[string]any)["questions"].([]any)[0].(map[string]any)
	if rq["score"] != nil || rq["section"] != nil {
		t.Fatalf("recap q: %v", rq)
	}
	if v := version(); v != 5 {
		t.Errorf("version %d", v)
	}
}

// uploadBody baut einen multipart-Body mit Feld "file".
func uploadBody(t *testing.T, filename string, data []byte) ([]byte, map[string]string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, filename))
	h.Set("Content-Type", "image/png")
	w, _ := mw.CreatePart(h)
	_, _ = w.Write(data)
	_ = mw.Close()
	return buf.Bytes(), map[string]string{"Content-Type": mw.FormDataContentType()}
}

func TestContentUpload(t *testing.T) {
	env := newEnv(t)
	owner := env.admin(t, "chef", roleOwner)
	newsy := env.admin(t, "newsy", roleTrainer, "news")
	plain := env.admin(t, "plain", roleTrainer)
	member := env.member(t, "k@example.de")

	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	dir := env.srv.cfg.UploadDir

	// Echtes PNG (Dateiname bleibt unbeachtet, auch ein Pfad darin)
	body, hdr := uploadBody(t, "../../etc/evil.html", pngBuf.Bytes())
	code, raw := env.doRaw(t, owner, "POST", "/api/admin/upload", body, hdr)
	var res map[string]string
	_ = json.Unmarshal(raw, &res)
	if code != 200 || !strings.HasPrefix(res["path"], "/uploads/") || !strings.HasSuffix(res["path"], ".png") {
		t.Fatalf("upload: %d %s", code, raw)
	}
	name := strings.TrimPrefix(res["path"], "/uploads/")
	if strings.ContainsAny(name, "/\\") || strings.Contains(name, "evil") {
		t.Fatalf("Dateiname: %s", name)
	}
	st, err := os.Stat(filepath.Join(dir, name))
	if err != nil || st.Mode().Perm() != 0o640 {
		t.Fatalf("Datei: %v %v", err, st)
	}
	// News-Recht reicht
	if code, _ := env.doRaw(t, newsy, "POST", "/api/admin/upload", body, hdr); code != 200 {
		t.Fatalf("news-upload: %d", code)
	}

	// Abgelehnt: HTML als .png, SVG, GIF, leere Datei, PNG-Signatur ohne gültigen Inhalt, Text
	rejects := map[string][]byte{
		"html":    []byte("<html><script>alert(1)</script></html>"),
		"svg":     []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"gif":     []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"),
		"leer":    {},
		"pngkopf": append([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}, []byte("kein bild, nur Kopf")...),
		"riff":    []byte("RIFF\x04\x00\x00\x00WEBPxxxxxxxxxxxx"),
	}
	for n, data := range rejects {
		t.Run("reject-"+n, func(t *testing.T) {
			b, h := uploadBody(t, "bild.png", data)
			code, raw := env.doRaw(t, owner, "POST", "/api/admin/upload", b, h)
			if code != 415 && code != 400 {
				t.Fatalf("erwartet 415/400, bekam %d %s", code, raw)
			}
		})
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Errorf("Dateien im Upload-Ordner: %d", len(entries))
	}
	// zu groß
	big := append(append([]byte{}, pngBuf.Bytes()...), make([]byte, 8<<20)...)
	b, h := uploadBody(t, "x.png", big)
	if code, _ := env.doRaw(t, owner, "POST", "/api/admin/upload", b, h); code != 413 {
		t.Fatalf("zu groß: %d", code)
	}
	// ohne Feld "file"
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("andere", "x")
	_ = mw.Close()
	if code, _ := env.doRaw(t, owner, "POST", "/api/admin/upload", buf.Bytes(), map[string]string{"Content-Type": mw.FormDataContentType()}); code != 400 {
		t.Fatalf("ohne file: %d", code)
	}
	// Rechte
	if code, _ := env.doRaw(t, plain, "POST", "/api/admin/upload", body, hdr); code != 403 {
		t.Fatalf("trainer: %d", code)
	}
	if code, _ := env.doRaw(t, member, "POST", "/api/admin/upload", body, hdr); code != 401 {
		t.Fatalf("kunde: %d", code)
	}
	if code, _ := env.doRaw(t, anon(), "POST", "/api/admin/upload", body, hdr); code != 401 {
		t.Fatalf("anonym: %d", code)
	}
}

func TestContentContact(t *testing.T) {
	env := newEnv(t)
	contentFixture(t, env)
	ip := func(n int) *client { c := anon(); c.ip = fmt.Sprintf("198.51.100.%d", n); return c }
	valid := func() map[string]any {
		return map[string]any{"formId": "allgemein", "consent": true, "fields": map[string]any{"Name": "Lena", "E-Mail": "lena@example.de", "Nachricht": "Hallo", "Beliebig": "x"}}
	}
	count := func() int {
		var n int
		_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM contact_messages`).Scan(&n)
		return n
	}

	c := ip(1)
	if code, b := env.do(t, c, "POST", "/api/contact", valid()); code != 200 || b["ok"] != true || count() != 1 {
		t.Fatalf("gültig: %d %v", code, b)
	}
	var fields string
	_ = env.pool.QueryRow(t.Context(), `SELECT fields::text FROM contact_messages`).Scan(&fields)
	if strings.Contains(fields, "Beliebig") {
		t.Errorf("unbekanntes Feld gespeichert: %s", fields)
	}
	errs := map[string]func(map[string]any){
		"Unbekanntes Formular.":                     func(m map[string]any) { m["formId"] = "nope" },
		"Bitte stimme der Datenschutzerklärung zu.": func(m map[string]any) { m["consent"] = false },
		"Bitte gib deinen Namen an.":                func(m map[string]any) { m["fields"].(map[string]any)["Name"] = "  " },
		"Bitte gib eine gültige E-Mail-Adresse an.": func(m map[string]any) { m["fields"].(map[string]any)["E-Mail"] = "x@y" },
	}
	for msg, mut := range errs {
		m := valid()
		mut(m)
		code, b := env.do(t, ip(2+len(msg)%50), "POST", "/api/contact", m)
		if code != 400 || b["error"] != msg || b["ok"] != false {
			t.Errorf("%s: %d %v", msg, code, b)
		}
	}
	// Honeypot: ok, aber nichts gespeichert
	m := valid()
	m["website"] = "http://spam"
	before := count()
	if code, b := env.do(t, ip(70), "POST", "/api/contact", m); code != 200 || b["ok"] != true || count() != before {
		t.Fatalf("honeypot: %d %v", code, b)
	}
	// Rate-Limit je IP
	rl := ip(80)
	for i := 0; i < 5; i++ {
		if code, _ := env.do(t, rl, "POST", "/api/contact", valid()); code != 200 {
			t.Fatalf("versuch %d: %d", i, code)
		}
	}
	if code, b := env.do(t, rl, "POST", "/api/contact", valid()); code != 429 || b["ok"] != false {
		t.Fatalf("limit: %d %v", code, b)
	}
	if code, _ := env.do(t, ip(81), "POST", "/api/contact", valid()); code != 200 {
		t.Fatalf("andere IP: %d", code)
	}
}

func TestContentLinkValidation(t *testing.T) {
	f := cf{k: "x", l: "Link", t: "link"}
	ok := []string{"/", "/shop", "/kurse/a?b=1#c", "#/kurse", "#anker", "mailto:a@b.de", "tel:+49123", "https://example.de/x", "http://example.de"}
	bad := []string{`/\evil.example`, `\\evil.example`, "//evil.example", "/ /x", "/\t/x", " /shop", "\t/shop", " https://a.de", "javascript:alert(1)",
		"JaVaScRiPt:alert(1)", "data:text/html,x", "evil.example", `https://a.de\@b.de`, "/a b", "/\x7f"}
	for _, s := range ok {
		if _, err := contentCheckText(f, s); err != nil {
			t.Errorf("%q sollte erlaubt sein: %v", s, err)
		}
	}
	for _, s := range bad {
		if _, err := contentCheckText(f, s); err == nil {
			t.Errorf("%q sollte abgelehnt werden", s)
		}
	}
}

// webpFixture baut eine minimale WebP-Datei mit dem angegebenen ersten Chunk.
func webpFixture(chunk string, payload []byte) []byte {
	b := []byte("RIFF\x00\x00\x00\x00WEBP" + chunk + "\x00\x00\x00\x00")
	binary.LittleEndian.PutUint32(b[16:20], uint32(len(payload)))
	b = append(b, payload...)
	binary.LittleEndian.PutUint32(b[4:8], uint32(len(b)-8))
	return b
}

func TestContentImageKindWebP(t *testing.T) {
	vp8x := []byte{0, 0, 0, 0, 9, 0, 0, 4, 0, 0} // Leinwand 10 x 5
	vp8l := []byte{0x2F, 9, 0, 0, 0, 0}          // 10 x 1
	vp8 := []byte{0, 0, 0, 0x9D, 0x01, 0x2A, 10, 0, 5, 0}
	for name, b := range map[string][]byte{"vp8x": webpFixture("VP8X", vp8x), "vp8l": webpFixture("VP8L", vp8l), "vp8": webpFixture("VP8 ", vp8)} {
		if contentImageKind(b) != "webp" {
			t.Errorf("%s sollte als WebP gelten", name)
		}
	}
	huge := append([]byte{}, vp8x...)
	huge[4], huge[5], huge[6] = 0xFF, 0xFF, 0x0F // Breite > 12000
	trailing := append(webpFixture("VP8X", vp8x), []byte("<script>alert(1)</script>")...)
	short := webpFixture("VP8X", vp8x[:4])
	badStart := webpFixture("VP8 ", []byte{0, 0, 0, 1, 2, 3, 10, 0, 5, 0})
	badSig := webpFixture("VP8L", []byte{0x00, 9, 0, 0, 0, 0})
	for name, b := range map[string][]byte{
		"zu breit": webpFixture("VP8X", huge), "Anhang": trailing, "zu kurz": short, "Startcode": badStart,
		"VP8L-Signatur": badSig, "unbekannter Chunk": webpFixture("JUNK", vp8x), "nur Kopf": []byte("RIFF\x04\x00\x00\x00WEBPxxxxxxxxxxxx"),
	} {
		if contentImageKind(b) != "" {
			t.Errorf("%s sollte abgelehnt werden", name)
		}
	}
	// JPEG/PNG mit unplausiblen Maßen
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	if contentImageKind(pngBuf.Bytes()) != "png" {
		t.Error("PNG")
	}
	wide := append([]byte{}, pngBuf.Bytes()...)
	binary.BigEndian.PutUint32(wide[16:20], 13000) // Breite im IHDR (CRC-Fehler stört DecodeConfig nicht)
	if contentImageKind(wide) != "" {
		t.Error("PNG mit 13000 px Breite sollte abgelehnt werden")
	}
}
