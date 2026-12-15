package httpapi

import (
	"strings"
	"testing"
)

func TestShopOrderUsesServerPrices(t *testing.T) {
	env := newEnv(t)
	contentFixture(t, env)
	m := env.member(t, "k@example.de")
	other := env.member(t, "o@example.de")
	owner := env.admin(t, "chef", roleOwner)

	// Produkte mit Preisen (aktiv, auch ausverkauft markiert), inaktive fehlen
	code, b := env.do(t, m, "GET", "/api/member/shop", nil)
	prods, _ := b["products"].([]any)
	if code != 200 || len(prods) != 3 {
		t.Fatalf("shop: %d %v", code, b)
	}
	first := prods[0].(map[string]any)
	if first["id"] != "p1" || first["price"] != 34.9 || len(first["variants"].([]any)) != 2 {
		t.Fatalf("p1: %v", first)
	}

	// Manipulierte Preise/Namen/Summe werden ignoriert
	code, b = env.do(t, m, "POST", "/api/order", map[string]any{
		"consent": true, "total": 0.01, "customer": map[string]any{"phone": "0176 123", "note": "Bitte Schoko", "name": "Fake", "email": "fake@example.de"},
		"items": []any{
			map[string]any{"productId": "p1", "qty": 2, "variant": "Schoko", "price": 0.01, "name": "Gratis", "sum": 0.02},
			map[string]any{"productId": "p4", "qty": 3, "price": 0},
			map[string]any{"productId": "p1", "qty": 1, "variant": "Schoko"}, // wird zusammengefasst
		}})
	if code != 200 || b["ok"] != true || b["total"] != 34.9*3+7.5 {
		t.Fatalf("order: %d %v", code, b)
	}
	no, _ := b["no"].(string)
	if !strings.HasPrefix(no, "MPT-") {
		t.Fatalf("no %v", b)
	}
	var name, email, note string
	var total float64
	if err := env.pool.QueryRow(t.Context(), `SELECT customer_name, customer_email, customer_note, total::float8 FROM orders WHERE no = $1`, no).Scan(&name, &email, &note, &total); err != nil {
		t.Fatal(err)
	}
	if name != "Kunde k@example.de" || email != "k@example.de" || note != "Bitte Schoko" || total != 112.2 {
		t.Fatalf("order db: %s %s %s %v", name, email, note, total)
	}
	var lines int
	var sum float64
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*), sum(sum)::float8 FROM order_items WHERE order_id = (SELECT id FROM orders WHERE no = $1) AND name <> 'Gratis' AND price > 1`, no).Scan(&lines, &sum)
	if lines != 2 || sum != 112.2 {
		t.Fatalf("items: %d %v", lines, sum)
	}

	bad := []struct {
		name  string
		items []any
		want  string
	}{
		{"leer", []any{}, "Deine Anfrage ist leer."},
		{"inaktiv", []any{map[string]any{"productId": "p2", "qty": 1}}, "Ein Produkt ist nicht (mehr) verfügbar."},
		{"unbekannt", []any{map[string]any{"productId": "nope", "qty": 1}}, "Ein Produkt ist nicht (mehr) verfügbar."},
		{"ausverkauft", []any{map[string]any{"productId": "p3", "qty": 1}}, "„Aus“ ist leider ausverkauft."},
		{"Variante fehlt", []any{map[string]any{"productId": "p1", "qty": 1}}, "Bitte wähle eine gültige Variante für „Whey“."},
		{"Variante falsch", []any{map[string]any{"productId": "p1", "qty": 1, "variant": "Gift"}}, "Bitte wähle eine gültige Variante für „Whey“."},
		{"Menge 0", []any{map[string]any{"productId": "p4", "qty": 0}}, "Ungültige Menge."},
		{"Menge negativ", []any{map[string]any{"productId": "p4", "qty": -3}}, "Ungültige Menge."},
		{"Menge gebrochen", []any{map[string]any{"productId": "p4", "qty": 1.5}}, "Ungültige Menge."},
		{"Menge 100", []any{map[string]any{"productId": "p4", "qty": 100}}, "Ungültige Menge."},
		{"zusammengefasst zu viel", []any{map[string]any{"productId": "p4", "qty": 15}, map[string]any{"productId": "p4", "qty": 10}}, "Pro Produkt sind maximal 20 Stück je Anfrage möglich."},
	}
	many := make([]any, 51)
	for i := range many {
		many[i] = map[string]any{"productId": "p4", "qty": 1}
	}
	bad = append(bad, struct {
		name  string
		items []any
		want  string
	}{"zu viele Positionen", many, "Deine Anfrage ist leer."})
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			code, b := env.do(t, m, "POST", "/api/order", map[string]any{"consent": true, "items": tc.items})
			if code != 400 || b["error"] != tc.want {
				t.Fatalf("%d %v", code, b)
			}
		})
	}
	if code, _ := env.do(t, m, "POST", "/api/order", map[string]any{"consent": false, "items": []any{map[string]any{"productId": "p4", "qty": 1}}}); code != 400 {
		t.Fatalf("ohne Einwilligung: %d", code)
	}
	var cnt int
	_ = env.pool.QueryRow(t.Context(), `SELECT count(*) FROM orders`).Scan(&cnt)
	if cnt != 1 {
		t.Fatalf("Anfragen nach Fehlern: %d", cnt)
	}

	// Admin: interne Notiz, Status
	_, ob := env.do(t, owner, "GET", "/api/admin/orders", nil)
	orders := ob["orders"].([]any)
	oid := orders[0].(map[string]any)["id"].(string)
	code, b = env.do(t, owner, "PATCH", "/api/admin/orders/"+oid, map[string]any{"status": "bestaetigt", "internalNote": "Nur intern"})
	ord, _ := b["order"].(map[string]any)
	if code != 200 || ord["status"] != "bestaetigt" || ord["internalNote"] != "Nur intern" {
		t.Fatalf("update: %d %v", code, b)
	}
	if code, _ := env.do(t, owner, "PATCH", "/api/admin/orders/"+oid, map[string]any{"status": "geschenkt"}); code != 400 {
		t.Fatalf("status: %d", code)
	}
	if code, _ := env.do(t, owner, "PATCH", "/api/admin/orders/nope", map[string]any{"status": "bereit"}); code != 404 {
		t.Fatalf("404: %d", code)
	}

	// Kunde sieht nur eigene, ohne interne Notiz; andere Kunden sehen nichts
	code, raw := env.doRaw(t, m, "GET", "/api/member/orders", nil, nil)
	if code != 200 || strings.Contains(string(raw), "internalNote") || strings.Contains(string(raw), "Nur intern") || !strings.Contains(string(raw), no) {
		t.Fatalf("member orders: %d %s", code, raw)
	}
	code, b = env.do(t, other, "GET", "/api/member/orders", nil)
	if code != 200 || len(b["orders"].([]any)) != 0 {
		t.Fatalf("fremde Anfragen: %d %v", code, b)
	}
}
