package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/xiaoxura/pharos/internal/store"
)

func TestSPAFallbackDoesNotMaskMissingAssets(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "pharos.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	srv := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), fstest.MapFS{
		"index.html":           {Data: []byte("<html>shell</html>")},
		"assets/app-new.js":    {Data: []byte("console.log(1)")},
		"fonts/Maple.woff":     {Data: []byte("woff")},
		"manifest.webmanifest": {Data: []byte("{}")},
	})

	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://probe.example.com"+path, nil))
		return rec
	}

	for _, p := range []string{"/assets/AdminView-OLDHASH.js", "/assets/index-OLD.css", "/fonts/missing.woff2"} {
		rec := get(p)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: want 404, got %d", p, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "shell") || strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") && strings.Contains(rec.Body.String(), "<html") {
			t.Fatalf("%s: must not serve index.html, got %q", p, rec.Body.String())
		}
	}

	if rec := get("/assets/app-new.js"); rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("existing asset: code=%d cache=%q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	for _, p := range []string{"/", "/nodes/abc123", "/admin/settings"} {
		rec := get(p)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "shell") {
			t.Fatalf("SPA route %s: code=%d body=%q", p, rec.Code, rec.Body.String())
		}
	}
}
