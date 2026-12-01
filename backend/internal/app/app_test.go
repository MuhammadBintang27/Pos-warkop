package app

import (
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

// Rute aplikasi dijawab index.html, juga di Windows tempat Static menjawab 403 untuk alamat yang bukan berkas.
func TestHalamanAplikasi(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dist dengan spasi") // seperti C:\Program Files\PSD POS\server\dist
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html>aplikasi"), 0o644)
	os.WriteFile(filepath.Join(dir, "assets", "app.js"), []byte("console.log(1)"), 0o644)

	if runtime.GOOS == "windows" {
		dir = `\\?\` + dir // Tauri memberi folder instalasi dalam bentuk ini
	}
	f := fiber.New()
	f.Use(halamanAplikasi(dir))
	f.Static("/", dir)

	for path, want := range map[string]string{
		"/":              "aplikasi",
		"/denah":         "aplikasi",
		"/laporan/waktu": "aplikasi",
		"/assets/app.js": "console.log(1)",
	} {
		res, err := f.Test(httptest.NewRequest("GET", path, nil))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 || !strings.Contains(string(body), want) {
			t.Errorf("GET %s = %d %q, want 200 berisi %q", path, res.StatusCode, body, want)
		}
	}
	if res, _ := f.Test(httptest.NewRequest("GET", "/assets/hilang.js", nil)); res.StatusCode == 200 {
		t.Errorf("berkas yang hilang tidak boleh dijawab 200")
	}
}
