package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
	"github.com/xiaoxura/pharos/internal/store"
)

func newFeatureTestServer(t *testing.T) (*httptest.Server, *http.Client, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "pharos.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(st, logger, nil)
	srv.SetBackupDir(filepath.Join(dir, "backups"))
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	resp, err := client.Post(ts.URL+"/api/setup", "application/json", strings.NewReader(`{"username":"admin","password":"password123","site_name":"Lab"}`))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("setup failed: %v %v", resp.StatusCode, err)
	}
	resp.Body.Close()
	return ts, client, st
}

func TestFeatureAPIs(t *testing.T) {
	ts, client, st := newFeatureTestServer(t)

	// Create node with metrics so export and Prometheus have data.
	nReq := `{"name":"edge-1","group_name":"prod","region":"HK","note":"secret note","traffic_limit_bytes":107374182400,"traffic_mode":"both","traffic_reset_day":1,"expires_at":1900000000}`
	resp, err := client.Post(ts.URL+"/api/admin/nodes", "application/json", strings.NewReader(nReq))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create node: %v %v", resp.StatusCode, err)
	}
	var created model.Node
	_ = json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()
	// Attach a metric directly.
	detail := &model.MetricDetail{Processes: []model.ProcessDetail{{PID: 1, Name: "init"}}}
	if err := st.InsertMetric(context.Background(), created.ID, model.MetricSnapshot{Timestamp: 1700000000, CPUPercent: 12, Detail: detail}); err != nil {
		t.Fatalf("insert metric: %v", err)
	}

	// Alert settings update
	alertBody := `{"alert_enabled":true,"alert_cpu":80,"alert_mem":85,"alert_disk":88,"alert_temp":75,"alert_traffic":90,"alert_expire_days":5,"alert_probe_loss":40,"notify_webhook":"https://example.com/hook?secret=topsecret","notify_telegram_token":"123456:SUPERSECRETTOKEN","notify_telegram_chat":"-1001"}`
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/admin/alerts/settings", strings.NewReader(alertBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err = client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("update alert settings: %v %v", resp.StatusCode, err)
	}
	var gotAlertSettings alertSettingsDTO
	_ = json.NewDecoder(resp.Body).Decode(&gotAlertSettings)
	resp.Body.Close()
	if gotAlertSettings.AlertCPU != 80 || gotAlertSettings.NotifyWebhook != "https://example.com/hook?secret=topsecret" {
		t.Fatalf("unexpected alert settings: %+v", gotAlertSettings)
	}
	cfg, _ := st.GetSettings(context.Background())
	if cfg.AlertCPU != 80 || cfg.SiteName != "Lab" {
		t.Fatalf("settings not preserved: %+v", cfg)
	}

	// Sanitized JSON config export must strip notification secrets.
	resp, err = client.Get(ts.URL + "/api/admin/system/export")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("json export: %v %v", resp.StatusCode, err)
	}
	exportBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(exportBytes), "SUPERSECRETTOKEN") || strings.Contains(string(exportBytes), "topsecret") {
		t.Fatalf("sanitized JSON export leaked notification secrets: %s", exportBytes)
	}

	// Incidents CRUD (public visible)
	resp, err = client.Post(ts.URL+"/api/admin/incidents", "application/json", strings.NewReader(`{"title":"Maintenance","message":"Reboot","kind":"maintenance","level":"warning","starts_at":0,"ends_at":0,"active":true}`))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create incident: %v %v", resp.StatusCode, err)
	}
	var inc model.Incident
	_ = json.NewDecoder(resp.Body).Decode(&inc)
	resp.Body.Close()
	resp, err = client.Get(ts.URL + "/api/incidents")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("public incidents: %v %v", resp.StatusCode, err)
	}
	var incList struct {
		Incidents []model.Incident `json:"incidents"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&incList)
	resp.Body.Close()
	if len(incList.Incidents) != 1 || incList.Incidents[0].Title != "Maintenance" {
		t.Fatalf("unexpected public incidents: %+v", incList.Incidents)
	}
	req, _ = http.NewRequest(http.MethodPut, ts.URL+"/api/admin/incidents/"+inc.ID, strings.NewReader(`{"title":"Maintenance","message":"Reboot","kind":"maintenance","level":"warning","starts_at":0,"ends_at":0,"active":false}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err = client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("update incident: %v %v", resp.StatusCode, err)
	}
	resp.Body.Close()

	// CSV node export
	resp, err = client.Get(ts.URL + "/api/admin/system/export/csv?type=nodes")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("nodes csv: %v %v", resp.StatusCode, err)
	}
	csvBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(csvBytes), "edge-1") || !strings.Contains(string(csvBytes), "id,name,group") {
		t.Fatalf("unexpected nodes csv: %s", csvBytes)
	}

	// Metrics CSV with custom range covering 1700000000
	resp, err = client.Get(ts.URL + "/api/admin/system/export/csv?type=metrics&node_id=" + created.ID + "&from=1699999000&to=1700001000")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("metrics csv: %v %v", resp.StatusCode, err)
	}
	csvBytes, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(csvBytes), "cpu_percent") || !strings.Contains(string(csvBytes), "12.00") {
		t.Fatalf("unexpected metrics csv: %s", csvBytes)
	}

	// Prometheus endpoint: authenticated admin sees billing expiry & proper # TYPE headers.
	resp, err = client.Get(ts.URL + "/metrics")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("metrics endpoint: %v %v", resp.StatusCode, err)
	}
	promBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	prom := string(promBytes)
	if !strings.Contains(prom, "# TYPE pharos_node_cpu_percent gauge") ||
		!strings.Contains(prom, "pharos_node_online{") ||
		!strings.Contains(prom, `node="edge-1"`) ||
		!strings.Contains(prom, "pharos_node_traffic_used_bytes") ||
		!strings.Contains(prom, "pharos_node_billing_expires_timestamp_seconds") {
		t.Fatalf("unexpected authenticated prometheus output: %s", prom)
	}
	// Public (unauthenticated) scrape also exposes billing expiry (only private note and sensitive host fields are admin-only).
	pubResp, err := http.Get(ts.URL + "/metrics")
	if err != nil || pubResp.StatusCode != http.StatusOK {
		t.Fatalf("public metrics endpoint: %v %v", pubResp.StatusCode, err)
	}
	pubPromBytes, _ := io.ReadAll(pubResp.Body)
	pubResp.Body.Close()
	if !strings.Contains(string(pubPromBytes), "pharos_node_billing_expires_timestamp_seconds") {
		t.Fatalf("public prometheus output should include billing expiry")
	}
	if strings.Contains(prom, "203.0.113") {
		t.Fatalf("prometheus output should not leak private IPs")
	}

	// Backups: create, list, download, restore
	resp, err = client.Post(ts.URL+"/api/admin/system/backup", "application/json", nil)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("create backup: %v %v", resp.StatusCode, err)
	}
	var bInfo backupInfo
	_ = json.NewDecoder(resp.Body).Decode(&bInfo)
	resp.Body.Close()
	if bInfo.Name == "" || bInfo.SizeBytes == 0 {
		t.Fatalf("unexpected backup info: %+v", bInfo)
	}
	resp, err = client.Get(ts.URL + "/api/admin/system/backup")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("download backup: %v %v", resp.StatusCode, err)
	}
	dbBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.HasPrefix(dbBytes, []byte("SQLite format 3\x00")) {
		t.Fatalf("downloaded backup is not sqlite")
	}
	// Upload restore via multipart
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "backup.db")
	_, _ = fw.Write(dbBytes)
	_ = mw.Close()
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/admin/system/restore", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err = client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("restore: %v %v %s", resp.StatusCode, err, b)
	}
	resp.Body.Close()

	// Alert condition evaluation sanity: CPU/disk, human-readable traffic, and recently expired node (<24h ago).
	now := time.Now().Unix()
	conds := evaluateNodeConditions(store.SiteSettings{AlertCPU: 80, AlertMem: 80, AlertDisk: 80, AlertTemp: 80, AlertTraffic: 80, AlertExpireDays: 7}, model.NodeOverview{
		ID: "n1", Name: "edge-1", Online: true,
		Latest:  &model.MetricSnapshot{CPUPercent: 95, MemPercent: 50, DiskPercent: 85, Temperature: 70},
		Traffic: model.TrafficStats{UsedTotal: 90 << 30, LimitBytes: 100 << 30, UsedPercent: 90},
		Billing: model.BillingInfo{ExpiresAt: now - 3600}, // expired 1 hour ago
	})
	byKind := map[string]alertCondition{}
	for _, c := range conds {
		byKind[c.Kind] = c
	}
	if _, ok := byKind["cpu"]; !ok {
		t.Fatalf("expected cpu alert: %+v", conds)
	}
	if _, ok := byKind["mem"]; ok {
		t.Fatalf("did not expect mem alert: %+v", conds)
	}
	if _, ok := byKind["disk"]; !ok {
		t.Fatalf("expected disk alert: %+v", conds)
	}
	if _, ok := byKind["temp"]; ok {
		t.Fatalf("did not expect temp alert: %+v", conds)
	}
	if tr, ok := byKind["traffic"]; !ok || !strings.Contains(tr.Message, "GiB") {
		t.Fatalf("expected human-readable traffic alert, got %+v", tr)
	}
	if exp, ok := byKind["expire"]; !ok || exp.Severity != "critical" || !strings.Contains(exp.Title, "已到期") {
		t.Fatalf("expected critical expired alert for node expired 1h ago, got %+v", exp)
	}
}

func TestResolveAgentBinaryPlatformIsolation(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "pharos.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	srv := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	exeDir := filepath.Join(dir, "bin")
	_ = os.MkdirAll(exeDir, 0o755)
	_ = os.WriteFile(filepath.Join(exeDir, "pharos-agent"), []byte("local-bin"), 0o755)
	srv.SetAgentAssetDirs(filepath.Join(dir, "agents"), exeDir)

	if runtime.GOOS == "linux" {
		if p, ok := srv.resolveAgentBinary("pharos-agent-darwin-" + runtime.GOARCH); ok {
			t.Fatalf("must not serve local linux binary for darwin request, got %s", p)
		}
		if p, ok := srv.resolveAgentBinary("pharos-agent-windows-amd64.exe"); ok {
			t.Fatalf("must not serve local linux binary for windows request, got %s", p)
		}
		if _, ok := srv.resolveAgentBinary("pharos-agent-linux-" + runtime.GOARCH); !ok {
			t.Fatalf("expected local linux binary fallback to match host platform")
		}
	}
}

func TestAlertOfflineDoesNotFalselyResolveAndMCPPreservesProbeFields(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "pharos.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	_, _ = st.SetupAdmin(ctx, "admin", "password123", "Lab", "")
	srv := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)

	// Node with active CPU alert goes offline -> CPU alert must remain firing (not falsely resolved).
	node, err := st.CreateNode(ctx, store.NodeUpsertInput{Name: "offline-test"})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	_ = st.TouchNodeLastSeen(ctx, node.ID, time.Now().Add(-5*time.Minute).Unix())
	cpuAlert, err := st.CreateAlert(ctx, model.AlertEvent{
		NodeID: node.ID, NodeName: node.Name, Kind: "cpu", Severity: "warning",
		Title: "CPU high", Message: "CPU 99%", StartedAt: time.Now().Unix(),
	})
	if err != nil {
		t.Fatalf("create alert: %v", err)
	}
	srv.evaluateAlerts(ctx)
	active, err := st.ListActiveAlerts(ctx)
	if err != nil {
		t.Fatalf("list active alerts: %v", err)
	}
	foundCPU := false
	for _, a := range active {
		if a.ID == cpuAlert.ID {
			foundCPU = true
		}
	}
	if !foundCPU {
		t.Fatalf("expected CPU alert to remain firing while node is offline, active=%+v", active)
	}

	// MCP update_probe preserves expect_status, keyword, and scope when omitted, and updates node_ids when provided.
	p, err := st.CreateProbeTarget(ctx, "HTTPCheck", model.ProbeTypeHTTP, "https://example.com", 60, true, 204, "alive")
	if err != nil {
		t.Fatalf("create probe: %v", err)
	}
	rawArgs, _ := json.Marshal(map[string]any{"probe_id": p.ID, "name": "HTTPCheckRenamed"})
	res, err := srv.mcpUpdateProbe(ctx, rawArgs)
	if err != nil {
		t.Fatalf("mcpUpdateProbe: %v", err)
	}
	updated := res.(model.ProbeTarget)
	if updated.ExpectStatus != 204 || updated.Keyword != "alive" || !updated.AllNodes {
		t.Fatalf("mcpUpdateProbe wiped HTTP check or scope fields: %+v", updated)
	}
	scopeArgs, _ := json.Marshal(map[string]any{"probe_id": p.ID, "node_ids": []string{node.ID}})
	resScoped, err := srv.mcpUpdateProbe(ctx, scopeArgs)
	if err != nil {
		t.Fatalf("mcpUpdateProbe scoped: %v", err)
	}
	scoped := resScoped.(model.ProbeTarget)
	if scoped.AllNodes || len(scoped.NodeIDs) != 1 || scoped.NodeIDs[0] != node.ID {
		t.Fatalf("expected scoped probe on node %s, got %+v", node.ID, scoped)
	}

	// Telegram transport error must not leak bot token.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	err = postTelegram(cctx, "999999:LEAKED_TOKEN_CHECK", "123", notifyPayload{Title: "t", Message: "m"})
	if err == nil || strings.Contains(err.Error(), "LEAKED_TOKEN_CHECK") {
		t.Fatalf("postTelegram leaked token in error: %v", err)
	}
}

func TestWebhookAdaptersDebounceAndTLSCertAlert(t *testing.T) {
	// 1. Webhook payload adapters for all 6 supported platforms.
	p := notifyPayload{Title: "CPU high", Message: "node-1 at 95%", Level: "critical", Event: "firing"}
	checks := map[string]string{
		"generic":  `"event":"firing"`,
		"feishu":   `"msg_type":"text"`,
		"dingtalk": `"msgtype":"text"`,
		"wecom":    `"msgtype":"text"`,
		"bark":     `"timeSensitive"`,
		"discord":  `**CPU high**`,
	}
	for kind, want := range checks {
		b, err := buildWebhookBody(kind, p)
		if err != nil || !strings.Contains(string(b), want) {
			t.Fatalf("webhook kind %q expected %q in %s (err=%v)", kind, want, b, err)
		}
	}

	// 2. Alert hold-count debounce + TLS certificate expiry alert.
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "pharos.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	_, _ = st.SetupAdmin(ctx, "admin", "password123", "Lab", "")
	cfg, _ := st.GetSettings(ctx)
	cfg.AlertCPU = 80
	cfg.AlertHoldCount = 2
	cfg.AlertTLSDays = 14
	if err := st.UpdateSettings(ctx, cfg); err != nil {
		t.Fatalf("update settings: %v", err)
	}

	srv := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	node, err := st.CreateNode(ctx, store.NodeUpsertInput{Name: "tls-node"})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	// Simulate an online agent with high CPU.
	now := time.Now()
	srv.hub.mu.Lock()
	srv.hub.agents[node.ID] = &liveAgent{
		nodeID:   node.ID,
		lastSeen: now,
		latest:   &model.MetricSnapshot{Timestamp: now.Unix(), CPUPercent: 95},
	}
	srv.hub.mu.Unlock()

	// Create TLS probe with 10 days remaining (<= 14 threshold).
	tlsProbe, err := st.CreateProbeTarget(ctx, "MainTLS", model.ProbeTypeTLS, "example.com:443", 60, true, 0, "")
	if err != nil {
		t.Fatalf("create tls probe: %v", err)
	}
	if err := st.InsertProbeResults(ctx, node.ID, []model.ProbeResult{
		{TargetID: tlsProbe.ID, Timestamp: now.Unix(), LatencyMs: 20, Success: true, Detail: "证书剩余 10 天", Extra: 10},
	}); err != nil {
		t.Fatalf("insert tls result: %v", err)
	}

	// First tick: CPU alert should be held (streak 1 < 2), TLS cert alert fires immediately.
	srv.evaluateAlerts(ctx)
	active, _ := st.ListActiveAlerts(ctx)
	hasCPU, hasTLS := false, false
	for _, a := range active {
		if a.Kind == "cpu" {
			hasCPU = true
		}
		if a.Kind == "tls:"+tlsProbe.ID {
			hasTLS = true
		}
	}
	if hasCPU {
		t.Fatalf("expected CPU alert to be debounced on first evaluation tick")
	}
	if !hasTLS {
		t.Fatalf("expected TLS cert expiry alert to fire, active=%+v", active)
	}

	// Second tick: CPU streak reaches 2 -> CPU alert now fires.
	srv.evaluateAlerts(ctx)
	active, _ = st.ListActiveAlerts(ctx)
	for _, a := range active {
		if a.Kind == "cpu" {
			hasCPU = true
		}
	}
	if !hasCPU {
		t.Fatalf("expected CPU alert to fire on second consecutive breach tick")
	}
}

func TestProbeLossAlertMinSamples(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "pharos.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	_, _ = st.SetupAdmin(ctx, "admin", "password123", "Lab", "")
	cfg, _ := st.GetSettings(ctx)
	cfg.AlertProbeLoss = 50
	if err := st.UpdateSettings(ctx, cfg); err != nil {
		t.Fatalf("update settings: %v", err)
	}

	srv := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	node, err := st.CreateNode(ctx, store.NodeUpsertInput{Name: "probe-node"})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	probe, err := st.CreateProbeTarget(ctx, "SH-CT", model.ProbeTypeICMP, "202.96.209.133", 60, true, 0, "")
	if err != nil {
		t.Fatalf("create probe: %v", err)
	}

	now := time.Now().Unix()
	// 2 failed samples (< 3 minimum) should not trigger alert yet.
	if err := st.InsertProbeResults(ctx, node.ID, []model.ProbeResult{
		{TargetID: probe.ID, Timestamp: now - 120, LatencyMs: -1, Success: false},
		{TargetID: probe.ID, Timestamp: now - 60, LatencyMs: -1, Success: false},
	}); err != nil {
		t.Fatalf("insert 2 probe results: %v", err)
	}
	srv.evaluateAlerts(ctx)
	active, _ := st.ListActiveAlerts(ctx)
	for _, a := range active {
		if a.Kind == "probe:"+probe.ID {
			t.Fatalf("expected probe loss alert to wait for at least 3 samples, got %+v", a)
		}
	}

	// 3rd failed sample meets minimum sample threshold and fires alert.
	if err := st.InsertProbeResults(ctx, node.ID, []model.ProbeResult{
		{TargetID: probe.ID, Timestamp: now, LatencyMs: -1, Success: false},
	}); err != nil {
		t.Fatalf("insert 3rd probe result: %v", err)
	}
	srv.evaluateAlerts(ctx)
	active, _ = st.ListActiveAlerts(ctx)
	found := false
	for _, a := range active {
		if a.Kind == "probe:"+probe.ID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected probe loss alert to fire once 3 samples reach threshold, active=%+v", active)
	}
}
