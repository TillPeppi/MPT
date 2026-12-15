package httpapi

import (
	"cmp"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"

	"mpt/api/internal/apigen"
)

// Hochgeladene Bilder: Name = 32 Hex + Endung (siehe content_upload.go). Nur solche Namen werden gelesen/ausgeliefert,
// damit kein Pfad aus dem Request ins Dateisystem gelangt.
var uploadNameRe = regexp.MustCompile(`^[0-9a-f]{32}\.(jpg|png|webp)$`)

var uploadTypes = map[string]string{".jpg": "image/jpeg", ".png": "image/png", ".webp": "image/webp"}

// serveUpload: GET /uploads/{name} (öffentlich; Bilder der Website). Next.js leitet /uploads/* per Rewrite hierher.
func (s *Server) serveUpload(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if !uploadNameRe.MatchString(name) {
		writeError(w, http.StatusNotFound, "Nicht gefunden.")
		return
	}
	f, err := os.Open(filepath.Join(s.cfg.UploadDir, name))
	if err != nil {
		writeError(w, http.StatusNotFound, "Nicht gefunden.")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "Nicht gefunden.")
		return
	}
	h := w.Header()
	h.Set("Content-Type", uploadTypes[filepath.Ext(name)])
	// Dateinamen sind zufällig und unveränderlich → lange cachen. Kein Skript-Kontext für Bilder.
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "cross-origin")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// ListUploadedImages: GET /api/admin/images (jedes Admin-Konto; nur Dateinamen, neueste zuerst)
func (h *handlers) ListUploadedImages(ctx context.Context, _ apigen.ListUploadedImagesRequestObject) (apigen.ListUploadedImagesResponseObject, error) {
	if _, err := h.s.requireAdmin(ctx, permStaff); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(h.s.cfg.UploadDir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	type item struct {
		path string
		mod  int64
	}
	items := []item{}
	for _, e := range entries {
		if !e.Type().IsRegular() || !uploadNameRe.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, item{strings.TrimRight(h.s.cfg.UploadURLPrefix, "/") + "/" + e.Name(), info.ModTime().UnixNano()})
	}
	slices.SortFunc(items, func(a, b item) int { return cmp.Compare(b.mod, a.mod) })
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.path)
	}
	return apigen.ListUploadedImages200JSONResponse{Images: out}, nil
}
