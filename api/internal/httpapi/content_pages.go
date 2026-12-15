package httpapi

// Admin: Seitenabschnitte und Seiten-SEO ändern (Layout bleibt im Code, nur Daten).

import (
	"context"
	"encoding/json"
	"sort"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

func contentKeys(m map[string]any) []string {
	k := make([]string, 0, len(m))
	for key := range m {
		k = append(k, key)
	}
	sort.Strings(k)
	return k
}

// UpdatePageBlock: PUT /api/admin/pages/{pageId}/blocks/{blockId}
func (h *handlers) UpdatePageBlock(ctx context.Context, req apigen.UpdatePageBlockRequestObject) (apigen.UpdatePageBlockResponseObject, error) {
	a, err := h.s.requireAdmin(ctx, permContent)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	var out []byte
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if err := q.ContentLock(ctx, "content:site"); err != nil {
			return err
		}
		page, err := q.GetPage(ctx, req.PageId)
		if isNoRows(err) {
			return Fail(404, "Abschnitt nicht gefunden.")
		}
		if err != nil {
			return err
		}
		var blocks []map[string]any
		if err := json.Unmarshal(page.Blocks, &blocks); err != nil {
			return err
		}
		var block map[string]any
		for _, b := range blocks {
			if id, _ := b["id"].(string); id == req.BlockId {
				block = b
			}
		}
		if block == nil {
			return Fail(404, "Abschnitt nicht gefunden.")
		}
		fields := []string{}
		if req.Body.Hidden != nil {
			block["hidden"] = *req.Body.Hidden
			fields = append(fields, "hidden")
		}
		if req.Body.Props != nil {
			typ, _ := block["type"].(string)
			defs, ok := contentBlockFields[typ]
			if !ok {
				return Fail(400, "Dieser Abschnitt kann nicht bearbeitet werden.")
			}
			clean, err := contentSanitize(defs, map[string]any(*req.Body.Props), false)
			if err != nil {
				return err
			}
			props, _ := block["props"].(map[string]any)
			if props == nil {
				props = map[string]any{}
			}
			for k, v := range clean {
				props[k] = v
			}
			block["props"] = props
			fields = append(fields, contentKeys(clean)...)
		}
		raw, err := json.Marshal(blocks)
		if err != nil {
			return err
		}
		if err := q.UpdatePageBlocks(ctx, store.UpdatePageBlocksParams{ID: page.ID, Blocks: raw}); err != nil {
			return err
		}
		if err := h.s.audit(ctx, q, adminActor(a), "content.block_update", "page", page.ID, map[string]any{"block": req.BlockId, "fields": fields}); err != nil {
			return err
		}
		out, err = json.Marshal(map[string]any{"block": block})
		return err
	})
	if err != nil {
		return nil, err
	}
	return contentJSON(out), nil
}

// UpdatePageSeo: PUT /api/admin/pages/{pageId}/seo
func (h *handlers) UpdatePageSeo(ctx context.Context, req apigen.UpdatePageSeoRequestObject) (apigen.UpdatePageSeoResponseObject, error) {
	a, err := h.s.requireAdmin(ctx, permContent)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, Fail(400, "Ungültige Anfrage.")
	}
	seo := map[string]any{}
	if t := optText(req.Body.Title, 70); t != "" {
		seo["title"] = t
	}
	if d := optText(req.Body.Description, 170); d != "" {
		seo["description"] = d
	}
	var out []byte
	err = h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		if err := q.ContentLock(ctx, "content:site"); err != nil {
			return err
		}
		if _, err := q.GetPage(ctx, req.PageId); err != nil {
			if isNoRows(err) {
				return Fail(404, "Seite nicht gefunden.")
			}
			return err
		}
		raw, _ := json.Marshal(seo)
		if err := q.UpdatePageSeoJSON(ctx, store.UpdatePageSeoJSONParams{ID: req.PageId, Seo: raw}); err != nil {
			return err
		}
		if err := h.s.audit(ctx, q, adminActor(a), "content.page_seo", "page", req.PageId, map[string]any{"fields": contentKeys(seo)}); err != nil {
			return err
		}
		page, err := q.GetPage(ctx, req.PageId)
		if err != nil {
			return err
		}
		out, err = json.Marshal(map[string]any{"page": contentPageJSON(page)})
		return err
	})
	if err != nil {
		return nil, err
	}
	return contentJSON(out), nil
}
