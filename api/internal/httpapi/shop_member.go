package httpapi

// Kunde: Shop. Produkte mit Preisen, Anfrage senden, eigene Anfragen. Namen und Preise kommen IMMER aus der
// Datenbank, nie aus dem Request. Die Summe rechnet der Server in Cent.

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

const (
	shopMaxLines      = 50 // Positionen je Anfrage
	shopMaxOpenOrders = 10 // offene Anfragen (neu/bestaetigt/bereit) je Kunde
	shopMaxLineQty    = 99 // Menge je Position
	shopMaxQtyPerKey  = 20 // Menge je Produkt+Variante (Positionen werden zusammengefasst)
)

// shopVariants: Varianten eines Produkts (eine pro Zeile).
func shopVariants(v string) []string {
	out := []string{}
	for _, l := range strings.Split(v, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// shopCents: numeric → Cent.
func shopCents(n pgtype.Numeric) int64 { return int64(math.Round(contentFloat(n) * 100)) }

// shopNumeric: Cent → numeric mit 2 Nachkommastellen.
func shopNumeric(c int64) pgtype.Numeric {
	var n pgtype.Numeric
	_ = n.Scan(fmt.Sprintf("%d.%02d", c/100, c%100))
	return n
}

// shopOrdersResponse lädt Anfragen samt Positionen (admin=false: ohne interne Notiz).
func (s *Server) shopOrdersResponse(ctx context.Context, rows []store.Order, admin bool) ([]apigen.Order, error) {
	ids := make([]string, len(rows))
	for i, o := range rows {
		ids[i] = o.ID
	}
	items := map[string][]store.OrderItem{}
	if len(ids) > 0 {
		all, err := s.q.ListOrderItems(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, it := range all {
			items[it.OrderID] = append(items[it.OrderID], it)
		}
	}
	out := make([]apigen.Order, 0, len(rows))
	for _, o := range rows {
		out = append(out, toAPIOrder(o, items[o.ID], admin))
	}
	return out, nil
}

// GetMemberShop: GET /api/member/shop
func (h *handlers) GetMemberShop(ctx context.Context, _ apigen.GetMemberShopRequestObject) (apigen.GetMemberShopResponseObject, error) {
	if _, err := h.s.requireMember(ctx); err != nil {
		return nil, err
	}
	rows, err := h.s.q.ListProducts(ctx)
	if err != nil {
		return nil, err
	}
	out := apigen.GetMemberShop200JSONResponse{Products: []apigen.ShopProduct{}}
	for _, p := range rows {
		if !p.Active {
			continue
		}
		out.Products = append(out.Products, apigen.ShopProduct{
			Id: p.ID, Name: p.Name, Unit: ptr(p.Unit), Variants: shopVariants(p.Variants),
			Price: float32(contentFloat(p.Price)), SoldOut: p.SoldOut,
		})
	}
	return out, nil
}

type shopLine struct {
	productID, variant string
	qty                int
}

// PostOrder: POST /api/order (nur angemeldete Kunden)
func (h *handlers) PostOrder(ctx context.Context, req apigen.PostOrderRequestObject) (apigen.PostOrderResponseObject, error) {
	m, err := h.s.requireMember(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	if b == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	if !b.Consent {
		return nil, Fail(400, "Bitte stimme der Datenschutzerklärung zu.")
	}
	if len(b.Items) == 0 || len(b.Items) > shopMaxLines {
		return nil, Fail(400, "Deine Anfrage ist leer.")
	}
	// Nur Produkt-ID, Variante und Menge werden aus dem Request übernommen.
	var lines []shopLine
	idSet := map[string]bool{}
	for _, it := range b.Items {
		q := float64(it.Qty)
		if q != math.Trunc(q) || q < 1 || q > shopMaxLineQty {
			return nil, Fail(400, "Ungültige Menge.")
		}
		if len(it.ProductId) > 64 {
			return nil, Fail(400, "Ein Produkt ist nicht (mehr) verfügbar.")
		}
		lines = append(lines, shopLine{productID: it.ProductId, variant: optText(it.Variant, 200), qty: int(q)})
		idSet[it.ProductId] = true
	}
	var phone, note string
	if c := b.Customer; c != nil {
		phone, note = optText(c.Phone, 60), optText(c.Note, 1000)
		if !validPhone(phone) {
			return nil, Fail(400, "Bitte gib eine gültige Telefonnummer an.")
		}
	}
	if phone == "" {
		phone = m.Phone
	}
	ids := make([]string, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}

	var res apigen.PostOrder200JSONResponse
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		// Begrenzung offener Anfragen je Kunde (Sperre je Kunde, damit parallele Anfragen das Limit nicht umgehen)
		if err := q.ApLockMember(ctx, "orders|"+m.ID); err != nil {
			return err
		}
		if open, err := q.CountOpenOrdersByMember(ctx, &m.ID); err != nil {
			return err
		} else if open >= shopMaxOpenOrders {
			return Fail(429, "Zu viele offene Anfragen.")
		}
		rows, err := q.GetProductsForOrder(ctx, ids)
		if err != nil {
			return err
		}
		prods := map[string]store.Product{}
		for _, p := range rows {
			prods[p.ID] = p
		}
		type key struct{ id, variant string }
		merged := map[key]int{}
		var order []key
		for _, l := range lines {
			p, ok := prods[l.productID]
			if !ok || !p.Active {
				return Fail(400, "Ein Produkt ist nicht (mehr) verfügbar.")
			}
			if p.SoldOut {
				return Fail(400, fmt.Sprintf("„%s“ ist leider ausverkauft.", p.Name))
			}
			variants := shopVariants(p.Variants)
			variant := ""
			if len(variants) > 0 {
				variant = l.variant
				found := false
				for _, v := range variants {
					found = found || v == variant
				}
				if !found {
					return Fail(400, fmt.Sprintf("Bitte wähle eine gültige Variante für „%s“.", p.Name))
				}
			}
			k := key{p.ID, variant}
			if _, seen := merged[k]; !seen {
				order = append(order, k)
			}
			merged[k] += l.qty
		}

		var total int64
		type item struct {
			p          store.Product
			variant    string
			qty        int
			price, sum int64
		}
		items := make([]item, 0, len(order))
		for _, k := range order {
			qty := merged[k]
			if qty > shopMaxQtyPerKey {
				return Fail(400, "Pro Produkt sind maximal 20 Stück je Anfrage möglich.")
			}
			p := prods[k.id]
			price := shopCents(p.Price)
			items = append(items, item{p: p, variant: k.variant, qty: qty, price: price, sum: price * int64(qty)})
			total += price * int64(qty)
		}

		o, err := q.InsertOrder(ctx, store.InsertOrderParams{
			MemberID: &m.ID, CustomerName: m.Name, CustomerEmail: m.Email, CustomerPhone: phone, CustomerNote: note,
			Total: shopNumeric(total),
		})
		if err != nil {
			return err
		}
		for i, it := range items {
			if err := q.InsertOrderItem(ctx, store.InsertOrderItemParams{
				OrderID: o.ID, Pos: int16(i + 1), ProductID: it.p.ID, Name: it.p.Name, Variant: it.variant,
				Qty: int32(it.qty), Price: shopNumeric(it.price), Sum: shopNumeric(it.sum),
			}); err != nil {
				return err
			}
		}
		if err := h.s.audit(ctx, q, memberActor(m), "shop.order_create", "order", o.ID, map[string]any{"no": o.No, "lines": len(items)}); err != nil {
			return err
		}
		res = apigen.PostOrder200JSONResponse{Ok: true, No: o.No, Total: float32(float64(total) / 100)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// GetMemberOrders: GET /api/member/orders (nur eigene, ohne interne Notiz)
func (h *handlers) GetMemberOrders(ctx context.Context, _ apigen.GetMemberOrdersRequestObject) (apigen.GetMemberOrdersResponseObject, error) {
	m, err := h.s.requireMember(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.s.q.ListOrdersByMember(ctx, &m.ID)
	if err != nil {
		return nil, err
	}
	orders, err := h.s.shopOrdersResponse(ctx, rows, false)
	if err != nil {
		return nil, err
	}
	return apigen.GetMemberOrders200JSONResponse{OrderListJSONResponse: apigen.OrderListJSONResponse{Orders: orders}}, nil
}
