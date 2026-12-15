package httpapi

import (
	"os"
	"path/filepath"
	"testing"
)

func TestServeUploadAndList(t *testing.T) {
	env := newEnv(t)
	dir := env.srv.cfg.UploadDir
	name := "0123456789abcdef0123456789abcdef.png"
	png := []byte("\x89PNG\r\n\x1a\nrest")
	if err := os.WriteFile(filepath.Join(dir, name), png, 0o640); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "geheim.txt"), []byte("x"), 0o640)

	code, body := env.doRaw(t, anon(), "GET", "/uploads/"+name, nil, nil)
	if code != 200 || string(body) != string(png) {
		t.Fatalf("auslieferung: %d", code)
	}
	for _, bad := range []string{"geheim.txt", "..%2Fgo.mod", "0123456789ABCDEF0123456789abcdef.png", "x.svg"} {
		if code, _ := env.doRaw(t, anon(), "GET", "/uploads/"+bad, nil, nil); code != 404 {
			t.Fatalf("%s: %d", bad, code)
		}
	}
	if code, _ := env.do(t, anon(), "GET", "/api/admin/images", nil); code != 401 {
		t.Fatal("liste ohne login")
	}
	tr := env.admin(t, "tr", roleTrainer)
	code, b := env.do(t, tr, "GET", "/api/admin/images", nil)
	imgs, _ := b["images"].([]any)
	if code != 200 || len(imgs) != 1 || imgs[0] != "/uploads/"+name {
		t.Fatalf("liste: %d %v", code, b)
	}
}
