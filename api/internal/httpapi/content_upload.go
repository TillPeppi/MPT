package httpapi

// Admin: Bild-Upload. Nur JPEG, PNG und WebP (kein SVG). Der Typ wird an den Magic Bytes erkannt, nie am Dateinamen
// oder Content-Type des Clients. Dateiname und Ablageort bestimmt allein der Server (kein Pfad aus dem Request).

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	_ "image/jpeg" // Dekoder für image.DecodeConfig
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	"mpt/api/internal/apigen"
	"mpt/api/internal/store"
)

const (
	contentMaxUpload   = 8 << 20 // 8 MiB
	contentMaxPixels   = 100_000_000
	contentMaxSideSize = 12_000
)

// contentImageKind erkennt das Bildformat an den Magic Bytes und prüft Kopfdaten (Maße, Struktur).
// Liefert Dateiendung ("jpg", "png", "webp") oder "".
func contentImageKind(b []byte) string {
	switch {
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(b)); err == nil && contentDimsOK(cfg.Width, cfg.Height) {
			return "jpg"
		}
	case len(b) >= 8 && bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}):
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(b)); err == nil && contentDimsOK(cfg.Width, cfg.Height) {
			return "png"
		}
	case len(b) >= 16 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		if w, h, ok := contentWebPDims(b); ok && contentDimsOK(w, h) {
			return "webp"
		}
	}
	return ""
}

// contentWebPDims prüft Container und ersten Chunk einer WebP-Datei (RIFF-Größe passt exakt zur Datei, Chunk VP8,
// VP8L oder VP8X mit plausibler Größe und gültigem Kopf) und liefert die Bildmaße.
func contentWebPDims(b []byte) (w, h int, ok bool) {
	if len(b) < 21 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return 0, 0, false
	}
	// RIFF-Größe zählt alles nach den ersten 8 Bytes; kein Anhang hinter dem Container erlaubt.
	if int64(binary.LittleEndian.Uint32(b[4:8]))+8 != int64(len(b)) {
		return 0, 0, false
	}
	size := int64(binary.LittleEndian.Uint32(b[16:20]))
	if size < 1 || 20+size > int64(len(b)) {
		return 0, 0, false
	}
	d := b[20:]
	switch string(b[12:16]) {
	case "VP8 ":
		// Frame-Tag (3 Bytes), Startcode 9D 01 2A, 14-Bit-Breite und -Höhe
		if size < 10 || d[3] != 0x9D || d[4] != 0x01 || d[5] != 0x2A {
			return 0, 0, false
		}
		return int(binary.LittleEndian.Uint16(d[6:8]) & 0x3FFF), int(binary.LittleEndian.Uint16(d[8:10]) & 0x3FFF), true
	case "VP8L":
		if size < 5 || d[0] != 0x2F {
			return 0, 0, false
		}
		bits := binary.LittleEndian.Uint32(d[1:5])
		return int(bits&0x3FFF) + 1, int(bits>>14&0x3FFF) + 1, true
	case "VP8X":
		if size < 10 {
			return 0, 0, false
		}
		return 1 + (int(d[4]) | int(d[5])<<8 | int(d[6])<<16), 1 + (int(d[7]) | int(d[8])<<8 | int(d[9])<<16), true
	}
	return 0, 0, false
}

func contentDimsOK(w, h int) bool {
	return w > 0 && h > 0 && w <= contentMaxSideSize && h <= contentMaxSideSize && w*h <= contentMaxPixels
}

// UploadImage: POST /api/admin/upload (multipart, Feld `file`)
func (h *handlers) UploadImage(ctx context.Context, req apigen.UploadImageRequestObject) (apigen.UploadImageResponseObject, error) {
	a, err := h.s.requireAdmin(ctx, permStaff)
	if err != nil {
		return nil, err
	}
	// Bilder dürfen alle hochladen, die Inhalte, News oder Shop pflegen.
	if !hasPerm(a, permContent) && !hasPerm(a, permNews) && !hasPerm(a, permShop) {
		return nil, errForbidden
	}
	if req.Body == nil {
		return nil, Fail(400, "Bitte wähle eine Bilddatei.")
	}
	var data []byte
	for {
		part, err := req.Body.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, Fail(400, "Ungültige Anfrage.")
		}
		if part.FormName() != "file" || data != nil {
			_ = part.Close()
			continue
		}
		data, err = io.ReadAll(io.LimitReader(part, contentMaxUpload+1))
		_ = part.Close()
		if err != nil {
			return nil, Fail(400, "Ungültige Anfrage.")
		}
		if data == nil {
			data = []byte{}
		}
	}
	if data == nil {
		return nil, Fail(400, "Bitte wähle eine Bilddatei.")
	}
	if len(data) > contentMaxUpload {
		return nil, Fail(413, "Die Datei ist zu groß (höchstens 8 MB).")
	}
	if len(data) < 12 {
		return nil, Fail(400, "Die Datei ist leer oder beschädigt.")
	}
	ext := contentImageKind(data)
	if ext == "" {
		return nil, Fail(415, "Erlaubt sind nur JPG-, PNG- und WebP-Bilder.")
	}

	rnd := make([]byte, 16)
	if _, err := rand.Read(rnd); err != nil {
		return nil, err
	}
	name := hex.EncodeToString(rnd) + "." + ext
	if err := os.MkdirAll(h.s.cfg.UploadDir, 0o750); err != nil {
		return nil, err
	}
	dst := filepath.Join(h.s.cfg.UploadDir, name)
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return nil, err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(dst)
		return nil, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(dst)
		return nil, err
	}
	if err := h.s.inTx(ctx, func(q *store.Queries, _ pgxTx) error {
		return h.s.audit(ctx, q, adminActor(a), "content.upload", "upload", name, map[string]any{"bytes": len(data), "type": ext})
	}); err != nil {
		_ = os.Remove(dst)
		return nil, err
	}
	prefix := strings.TrimRight(h.s.cfg.UploadURLPrefix, "/")
	return apigen.UploadImage200JSONResponse{Path: prefix + "/" + name}, nil
}
