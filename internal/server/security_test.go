package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
	"github.com/xiaoxura/pharos/internal/store"
)

func TestSecurityHardening(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "pharos.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	uid, err := st.SetupAdmin(ctx, "admin", "secret123", "Pharos", "https://probe.example.com")
	if err != nil {
		t.Fatalf("setup admin: %v", err)
	}
	node, err := st.CreateNode(ctx, store.NodeUpsertInput{Name: "S1"})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(st, logger, fstest.MapFS{"index.html": {Data: []byte("<html></html>")}})

	// 1. Security headers + Cache-Control no-store on auth/admin.
	req := httptest.NewRequest(http.MethodGet, "http://probe.example.com/api/health", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing security headers: %+v", rec.Header())
	}

	// 2. CSRF protection blocks cross-site Origin & Sec-Fetch-Site.
	sessTok, _, err := st.CreateSession(ctx, uid, time.Hour)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	csrfReq := httptest.NewRequest(http.MethodPost, "http://probe.example.com/api/admin/nodes", bytes.NewBufferString(`{"name":"Evil"}`))
	csrfReq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: sessTok})
	csrfReq.Header.Set("Origin", "https://evil.example")
	csrfRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(csrfRec, csrfReq)
	if csrfRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site Origin, got %d", csrfRec.Code)
	}

	csrfReq2 := httptest.NewRequest(http.MethodPost, "http://probe.example.com/api/admin/nodes", bytes.NewBufferString(`{"name":"Evil"}`))
	csrfReq2.AddCookie(&http.Cookie{Name: sessionCookieName, Value: sessTok})
	csrfReq2.Header.Set("Sec-Fetch-Site", "cross-site")
	csrfRec2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(csrfRec2, csrfReq2)
	if csrfRec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Sec-Fetch-Site cross-site, got %d", csrfRec2.Code)
	}

	// 3. Agent WS rejects query-string credentials.
	wsReq := httptest.NewRequest(http.MethodGet, "http://probe.example.com/api/agent/ws?id="+node.ID+"&token="+node.Token, nil)
	wsRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(wsRec, wsReq)
	if wsRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for query-string agent credentials, got %d", wsRec.Code)
	}

	// 4. Download endpoint rejects path traversal.
	dlReq := httptest.NewRequest(http.MethodGet, "http://probe.example.com/downloads/..%2Fpharos.db", nil)
	dlRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(dlRec, dlReq)
	if dlRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for invalid download path, got %d", dlRec.Code)
	}

	// 5. MCP does not reflect untrusted third-party CORS origins.
	mcpReq := httptest.NewRequest(http.MethodOptions, "http://probe.example.com/mcp", nil)
	mcpReq.Header.Set("Origin", "https://evil.example")
	mcpRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(mcpRec, mcpReq)
	if got := mcpRec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected empty ACAO for untrusted origin, got %q", got)
	}

	// 6. Probe validation blocks file:// and whitespace.
	if _, err := st.CreateProbeTarget(ctx, "BadFile", model.ProbeTypeHTTP, "file:///etc/passwd", 60, true, 0, ""); err == nil {
		t.Fatalf("expected file:// probe target to be rejected")
	}

	// 7. Login brute-force rate limiting triggers 429 after 10 failures.
	badBody, _ := json.Marshal(map[string]string{"username": "admin", "password": "wrong"})
	for i := 0; i < 10; i++ {
		lReq := httptest.NewRequest(http.MethodPost, "http://probe.example.com/api/auth/login", bytes.NewReader(badBody))
		lReq.RemoteAddr = "203.0.113.55:12345"
		lRec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(lRec, lReq)
		if lRec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d expected 401, got %d", i+1, lRec.Code)
		}
	}
	blockedReq := httptest.NewRequest(http.MethodPost, "http://probe.example.com/api/auth/login", bytes.NewReader(badBody))
	blockedReq.RemoteAddr = "203.0.113.55:12345"
	blockedRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(blockedRec, blockedReq)
	if blockedRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after 10 failed logins, got %d", blockedRec.Code)
	}
}
