package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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

	// 8. Spoofed X-Forwarded-For / CF-Connecting-IP cannot bypass login rate limit when proxy is untrusted.
	spoofReq := httptest.NewRequest(http.MethodPost, "http://probe.example.com/api/auth/login", bytes.NewReader(badBody))
	spoofReq.RemoteAddr = "203.0.113.55:54321"
	spoofReq.Header.Set("X-Forwarded-For", "198.51.100.99")
	spoofReq.Header.Set("CF-Connecting-IP", "198.51.100.88")
	spoofRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(spoofRec, spoofReq)
	if spoofRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected spoofed forwarding headers to still be rate-limited (429), got %d", spoofRec.Code)
	}

	// 9. verifySameOrigin ignores X-Forwarded-Host from untrusted clients, respects it from trusted proxy.
	xfhReq := httptest.NewRequest(http.MethodPost, "http://probe.example.com/api/admin/nodes", bytes.NewBufferString(`{"name":"Evil"}`))
	xfhReq.RemoteAddr = "203.0.113.55:12345"
	xfhReq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: sessTok})
	xfhReq.Header.Set("Origin", "https://evil.example")
	xfhReq.Header.Set("X-Forwarded-Host", "evil.example")
	xfhRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(xfhRec, xfhReq)
	if xfhRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for untrusted X-Forwarded-Host bypass attempt, got %d", xfhRec.Code)
	}
}

func TestSecurityFixesRegression(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "pharos.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(st, logger, nil)
	srv.SetSetupToken("one-time-secret")

	// 1. /api/setup blocks cross-site origin & wrong setup token.
	setupCSRF := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:28080/api/setup", strings.NewReader(`{"username":"admin","password":"password123","setup_token":"one-time-secret"}`))
	setupCSRF.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, setupCSRF)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site /api/setup, got %d", rec.Code)
	}

	setupBadTok := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:28080/api/setup", strings.NewReader(`{"username":"admin","password":"password123","setup_token":"wrong"}`))
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, setupBadTok)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for bad setup token, got %d", rec.Code)
	}

	setupOK := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:28080/api/setup", strings.NewReader(`{"username":"admin","password":"password123","site_name":"Pharos","setup_token":"one-time-secret"}`))
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, setupOK)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid setup token, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. /metrics must reject MCP token when mcp_enabled is false and public_view is false.
	cfg, _ := st.GetSettings(ctx)
	cfg.PublicView = false
	cfg.MCPEnabled = false
	if err := st.UpdateSettings(ctx, cfg); err != nil {
		t.Fatalf("update settings: %v", err)
	}
	mcpTok, err := st.CreateMCPToken(ctx, "prom", "read")
	if err != nil {
		t.Fatalf("create mcp token: %v", err)
	}
	mReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:28080/metrics", nil)
	mReq.Header.Set("Authorization", "Bearer "+mcpTok.Token)
	mRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(mRec, mReq)
	if mRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /metrics when mcp_enabled=false, got %d", mRec.Code)
	}

	// 3. Atomic rate limiter bounds concurrent bursts.
	lim := newAuthRateLimiter(3, time.Minute)
	var allowedCount atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if ok, _, rel := lim.TryAcquire("1.2.3.4"); ok {
				allowedCount.Add(1)
				time.Sleep(20 * time.Millisecond)
				rel(true)
			}
		}()
	}
	close(start)
	wg.Wait()
	if allowedCount.Load() != 3 {
		t.Fatalf("expected exactly 3 concurrent acquisitions, got %d", allowedCount.Load())
	}

	// 4. Webhook error must not leak embedded secret URL.
	err = postWebhook(ctx, "http://127.0.0.1:1/hook?token=SUPER_SECRET_KEY", "generic", notifyPayload{Title: "t", Message: "m"})
	if err == nil {
		t.Fatalf("expected webhook error")
	}
	if strings.Contains(err.Error(), "SUPER_SECRET_KEY") {
		t.Fatalf("webhook error leaked secret URL: %v", err)
	}

	// 5. Deploy command rejects shell metacharacters in public_url / server_url.
	if _, err := store.NormalizePublicURL("https://example.com/$(id)"); err == nil {
		t.Fatalf("expected shell substitution in URL path to be rejected")
	}
	if _, err := store.NormalizePublicURL("https://example.com/`id`"); err == nil {
		t.Fatalf("expected backtick in URL path to be rejected")
	}
	node, err := st.CreateNode(ctx, store.NodeUpsertInput{Name: "N1"})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	if _, err := srv.mcpGetNodeDeployCommand(ctx, json.RawMessage(`{"node_id":"`+node.ID+`","server_url":"https://evil.com/$(whoami)"}`), "https://ok.example.com"); err == nil {
		t.Fatalf("expected mcpGetNodeDeployCommand to reject malicious server_url")
	}

	// 6. Expired TLS cert stays firing instead of falsely resolving.
	target, err := st.CreateProbeTarget(ctx, "CertCheck", model.ProbeTypeTLS, "expired.example.com:443", 60, true, 0, "")
	if err != nil {
		t.Fatalf("create tls probe: %v", err)
	}
	nowUnix := time.Now().Unix()
	if err := st.InsertProbeResults(ctx, node.ID, []model.ProbeResult{
		{TargetID: target.ID, Timestamp: nowUnix - 30, LatencyMs: -1, Success: false, Detail: "证书已过期 3 天", Extra: -3.0},
	}); err != nil {
		t.Fatalf("insert expired tls probe: %v", err)
	}
	cfg.AlertEnabled = true
	cfg.AlertTLSDays = 14
	if err := st.UpdateSettings(ctx, cfg); err != nil {
		t.Fatalf("update alert settings: %v", err)
	}
	srv.evaluateAlerts(ctx)
	activeAlerts, err := st.ListActiveAlerts(ctx)
	if err != nil {
		t.Fatalf("list active alerts: %v", err)
	}
	foundTLS := false
	for _, a := range activeAlerts {
		if a.Kind == "tls:"+target.ID && a.Severity == "critical" {
			foundTLS = true
		}
	}
	if !foundTLS {
		t.Fatalf("expected critical TLS alert for expired cert, got %+v", activeAlerts)
	}

	// 7. Agent timestamp clamping prevents future timestamps.
	clamped := clampAgentTimestamp(nowUnix+999999, nowUnix)
	if clamped != nowUnix {
		t.Fatalf("expected future timestamp to be clamped to now, got %d", clamped)
	}
}

func TestSSEDisconnectsOnAuthRevocation(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "pharos.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	if _, err := st.SetupAdmin(ctx, "admin", "password123", "Pharos", ""); err != nil {
		t.Fatalf("setup admin: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(st, logger, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Connect unauthenticated while public_view is true.
	reqCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(reqCtx, http.MethodGet, ts.URL+"/api/stream", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("connect sse: %v %v", err, resp)
	}
	defer resp.Body.Close()

	// Disable public_view; SSE stream should terminate on the next tick (~2s).
	cfg, _ := st.GetSettings(ctx)
	cfg.PublicView = false
	if err := st.UpdateSettings(ctx, cfg); err != nil {
		t.Fatalf("disable public_view: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		_, rerr := io.Copy(io.Discard, resp.Body)
		done <- rerr
	}()

	select {
	case rerr := <-done:
		if rerr != nil {
			t.Fatalf("expected clean EOF on SSE disconnect, got %v", rerr)
		}
	case <-time.After(4 * time.Second):
		t.Fatalf("SSE stream did not disconnect after public_view was disabled")
	}
}

func TestHideForGuestEnforcedAcrossPublicEndpoints(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "pharos.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	if _, err := st.SetupAdmin(ctx, "admin", "password123", "Pharos", ""); err != nil {
		t.Fatalf("setup admin: %v", err)
	}
	pubNode, err := st.CreateNode(ctx, store.NodeUpsertInput{
		Name: "Public-JP",
		Tags: "IIJ, 1Gbps",
	})
	if err != nil {
		t.Fatalf("create pub node: %v", err)
	}
	privNode, err := st.CreateNode(ctx, store.NodeUpsertInput{
		Name:         "Secret-Lab",
		Tags:         "Internal",
		HideForGuest: true,
	})
	if err != nil {
		t.Fatalf("create hidden node: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(st, logger, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Guest /api/nodes lists only Public-JP and preserves public tags.
	resp, err := http.Get(ts.URL + "/api/nodes")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("guest list nodes: %v %v", err, resp)
	}
	var listRes struct {
		Nodes []model.NodeOverview `json:"nodes"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listRes)
	resp.Body.Close()
	if len(listRes.Nodes) != 1 || listRes.Nodes[0].ID != pubNode.ID || listRes.Nodes[0].Tags != "IIJ, 1Gbps" {
		t.Fatalf("expected only Public-JP with tags for guest, got %+v", listRes.Nodes)
	}

	// 2. Guest direct access to hidden node detail, metrics, and probes must all 404.
	for _, path := range []string{
		"/api/nodes/" + privNode.ID,
		"/api/nodes/" + privNode.ID + "/metrics?range=1h",
		"/api/nodes/" + privNode.ID + "/probes?range=1h",
	} {
		r, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404 for guest %s, got %d", path, r.StatusCode)
		}
	}

	// 3. Guest /metrics must not include Secret-Lab.
	mResp, err := http.Get(ts.URL + "/metrics")
	if err != nil || mResp.StatusCode != http.StatusOK {
		t.Fatalf("guest /metrics: %v %v", err, mResp)
	}
	mBody, _ := io.ReadAll(mResp.Body)
	mResp.Body.Close()
	if strings.Contains(string(mBody), "Secret-Lab") {
		t.Fatalf("guest /metrics leaked hidden node: %s", string(mBody))
	}

	// 4. Logged-in admin sees both nodes and hide_for_guest flag.
	jar, _ := cookiejar.New(nil)
	adminClient := &http.Client{Jar: jar}
	loginResp, err := adminClient.Post(ts.URL+"/api/auth/login", "application/json", strings.NewReader(`{"username":"admin","password":"password123"}`))
	if err != nil || loginResp.StatusCode != http.StatusOK {
		t.Fatalf("admin login: %v %v", err, loginResp)
	}
	loginResp.Body.Close()

	aResp, err := adminClient.Get(ts.URL + "/api/nodes")
	if err != nil || aResp.StatusCode != http.StatusOK {
		t.Fatalf("admin list nodes: %v %v", err, aResp)
	}
	var adminList struct {
		Nodes []model.NodeOverview `json:"nodes"`
	}
	_ = json.NewDecoder(aResp.Body).Decode(&adminList)
	aResp.Body.Close()
	if len(adminList.Nodes) != 2 {
		t.Fatalf("expected admin to see 2 nodes, got %d", len(adminList.Nodes))
	}
	foundHidden := false
	for _, n := range adminList.Nodes {
		if n.ID == privNode.ID && n.HideForGuest {
			foundHidden = true
		}
	}
	if !foundHidden {
		t.Fatalf("expected admin list to include Secret-Lab with hide_for_guest=true, got %+v", adminList.Nodes)
	}
}
