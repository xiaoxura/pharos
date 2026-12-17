package server

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/xiaoxura/pharos/internal/store"
)

// A partial PUT /api/admin/settings must not reset fields it does not mention.
// Regression: public_view/retention_days/site_name used to be plain values, so a
// body like {"site_subtitle":"x"} silently disabled public view and dropped
// retention to 1 day (deleting history on the next janitor run).
func TestAdminUpdateSettingsPartialKeepsUnsetFields(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "pharos.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	uid, err := st.SetupAdmin(ctx, "admin", "secret123", "My Probe", "https://probe.example.com")
	if err != nil {
		t.Fatalf("setup admin: %v", err)
	}
	cur, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cur.PublicView = true
	cur.RetentionDays = 90
	if err := st.UpdateSettings(ctx, cur); err != nil {
		t.Fatal(err)
	}
	sessTok, _, err := st.CreateSession(ctx, uid, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	srv := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), fstest.MapFS{"index.html": {Data: []byte("<html></html>")}})
	put := func(body string) int {
		req := httptest.NewRequest(http.MethodPut, "http://probe.example.com/api/admin/settings", bytes.NewBufferString(body))
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: sessTok})
		req.Header.Set("Origin", "http://probe.example.com")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec.Code
	}

	if code := put(`{"site_subtitle":"hello"}`); code != http.StatusOK {
		t.Fatalf("partial update: want 200, got %d", code)
	}
	got, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.SiteSubtitle != "hello" {
		t.Fatalf("site_subtitle not applied: %q", got.SiteSubtitle)
	}
	if !got.PublicView || got.RetentionDays != 90 || got.SiteName != "My Probe" {
		t.Fatalf("unset fields were reset: public_view=%v retention=%d site_name=%q", got.PublicView, got.RetentionDays, got.SiteName)
	}

	// Explicit values still apply, including false.
	if code := put(`{"public_view":false,"retention_days":30}`); code != http.StatusOK {
		t.Fatalf("explicit update: want 200, got %d", code)
	}
	got, _ = st.GetSettings(ctx)
	if got.PublicView || got.RetentionDays != 30 {
		t.Fatalf("explicit fields not applied: public_view=%v retention=%d", got.PublicView, got.RetentionDays)
	}

	// Out-of-range retention is rejected rather than silently clamped.
	for _, body := range []string{`{"retention_days":0}`, `{"retention_days":-5}`, `{"retention_days":366}`} {
		if code := put(body); code != http.StatusBadRequest {
			t.Fatalf("%s: want 400, got %d", body, code)
		}
	}
	got, _ = st.GetSettings(ctx)
	if got.RetentionDays != 30 {
		t.Fatalf("rejected update changed retention to %d", got.RetentionDays)
	}

	// GitHub mirror prefix persists, normalizes trailing slash, and survives unrelated partial updates.
	if code := put(`{"github_mirror":"https://gh-proxy.org"}`); code != http.StatusOK {
		t.Fatalf("save github_mirror: want 200, got %d", code)
	}
	got, _ = st.GetSettings(ctx)
	if got.GitHubMirror != "https://gh-proxy.org/" {
		t.Fatalf("github_mirror = %q, want %q", got.GitHubMirror, "https://gh-proxy.org/")
	}
	if code := put(`{"site_subtitle":"still-keeps-mirror"}`); code != http.StatusOK {
		t.Fatalf("partial update after mirror: want 200, got %d", code)
	}
	got, _ = st.GetSettings(ctx)
	if got.GitHubMirror != "https://gh-proxy.org/" {
		t.Fatalf("partial update cleared github_mirror: got %q", got.GitHubMirror)
	}
	// Invalid mirror prefix is rejected.
	if code := put(`{"github_mirror":"http://gh-proxy.org/"}`); code != http.StatusBadRequest {
		t.Fatalf("invalid github_mirror: want 400, got %d", code)
	}
	// Clearing mirror with empty string works.
	if code := put(`{"github_mirror":""}`); code != http.StatusOK {
		t.Fatalf("clear github_mirror: want 200, got %d", code)
	}
	got, _ = st.GetSettings(ctx)
	if got.GitHubMirror != "" {
		t.Fatalf("github_mirror not cleared: got %q", got.GitHubMirror)
	}
}
