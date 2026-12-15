package httpapi

// Admin: Shop-Anfragen (Recht „shop“).

import (
	"context"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

var shopStatuses = map[string]bool{"neu": true, "bestaetigt": true, "bereit": true, "abgeholt": true, "abgelehnt": true}

// ListAdminOrders: GET /api/admin/orders
func (h *handlers) ListAdminOrders(ctx context.Context, _ apigen.ListAdminOrdersRequestObject) (apigen.ListAdminOrdersResponseObject, error) {
	if _, err := h.s.requireAdmin(ctx, permShop); err != nil {
		return nil, err
	}
	rows, err := h.s.q.ListOrders(ctx)
	if err != nil {
		return nil, err
	}
	orders, err := h.s.shopOrdersResponse(ctx, rows, true)
	if err != nil {
		return nil, err
	}
	return apigen.ListAdminOrders200JSONResponse{OrderListJSONResponse: apigen.OrderListJSONResponse{Orders: orders}}, nil
}

// UpdateAdminOrder: PATCH /api/admin/orders/{id} (Status und interne Notiz; wie die Mock-API ohne feste Reihenfolge der Status)
func (h *handlers) UpdateAdminOrder(ctx context.Context, req apigen.UpdateAdminOrderRequestObject) (apigen.UpdateAdminOrderResponseObject, error) {
	a, err := h.s.requireAdmin(ctx, permShop)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	if req.Body.Status != nil && !shopStatuses[string(*req.Body.Status)] {
		return nil, Fail(400, "Ungültiger Status.")
	}
	var res apigen.UpdateAdminOrder200JSONResponse
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		o, err := q.GetOrderForUpdate(ctx, req.Id)
		if isNoRows(err) {
			return Fail(404, "Anfrage nicht gefunden.")
		}
		if err != nil {
			return err
		}
		status, note := o.Status, o.InternalNote
		fields := []string{}
		if req.Body.Status != nil {
			status = string(*req.Body.Status)
			fields = append(fields, "status")
		}
		if req.Body.InternalNote != nil {
			note = cleanText(*req.Body.InternalNote, 1000)
			fields = append(fields, "internalNote")
		}
		upd, err := q.UpdateOrderAdmin(ctx, store.UpdateOrderAdminParams{ID: o.ID, Status: status, InternalNote: note})
		if err != nil {
			return err
		}
		details := map[string]any{"fields": fields}
		if req.Body.Status != nil {
			details["status"] = status
		}
		if err := h.s.audit(ctx, q, adminActor(a), "shop.order_update", "order", o.ID, details); err != nil {
			return err
		}
		items, err := q.ListOrderItems(ctx, []string{o.ID})
		if err != nil {
			return err
		}
		res = apigen.UpdateAdminOrder200JSONResponse{Order: toAPIOrder(upd, items, true)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}
