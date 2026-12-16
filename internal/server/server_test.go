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
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/xiaoxura/pharos/internal/model"
	"github.com/xiaoxura/pharos/internal/store"
)

func TestServerSetupAuthAndAgentFlow(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(st, logger, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	// 1. Before setup: bootstrap reports initialized=false
	resp, err := client.Get(ts.URL + "/api/bootstrap")
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	var boot model.BootstrapStatus
	_ = json.NewDecoder(resp.Body).Decode(&boot)
	resp.Body.Close()
	if boot.Initialized {
		t.Fatalf("expected initialized=false before setup")
	}

	// 2. Run setup wizard
	setupBody := `{"username":"admin","password":"password123","site_name":"Pharos Lab"}`
	resp, err = client.Post(ts.URL+"/api/setup", "application/json", strings.NewReader(setupBody))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("setup failed: status=%v err=%v", resp.StatusCode, err)
	}
	_ = json.NewDecoder(resp.Body).Decode(&boot)
	resp.Body.Close()
	if !boot.Initialized || !boot.Authenticated || boot.SiteName != "Pharos Lab" {
		t.Fatalf("unexpected post-setup bootstrap: %+v", boot)
	}

	// 3. Second setup must be rejected with 409 Conflict
	resp, err = client.Post(ts.URL+"/api/setup", "application/json", strings.NewReader(setupBody))
	if err != nil || resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate setup, got %v err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()

	// 4. Create a node via admin API (cookie automatically sent) with 1000 MB monthly limit
	nodeReq := `{"name":"Edge-HK","group_name":"Production","region":"HK","note":"Test node","traffic_limit_bytes":1000000,"traffic_mode":"both","traffic_reset_day":1,"billing_price":29.9,"billing_currency":"USD","billing_cycle":"annual","expires_at":1900000000}`
	resp, err = client.Post(ts.URL+"/api/admin/nodes", "application/json", strings.NewReader(nodeReq))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("create node failed: status=%v err=%v", resp.StatusCode, err)
	}
	var created model.Node
	_ = json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()
	if created.ID == "" || created.Token == "" {
		t.Fatalf("expected generated id and token, got %+v", created)
	}

	// 5. Connect an Agent via WebSocket and report host_info + metrics
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/agent/ws"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	headers := http.Header{}
	headers.Set("X-Agent-ID", created.ID)
	headers.Set("X-Agent-Token", created.Token)
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: headers})
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}

	sendMsg := func(msg model.AgentMessage) {
		b, _ := json.Marshal(msg)
		if err := conn.Write(ctx, websocket.MessageText, b); err != nil {
			t.Fatalf("ws write: %v", err)
		}
	}

	sendMsg(model.AgentMessage{
		Type: "hello",
		HostInfo: &model.HostInfo{
			Hostname:       "edge-hk-01",
			PublicIPv4:     "203.0.113.10",
			PublicIPv6:     "2001:db8::1",
			GeoCountryCode: "HK",
			OS:             "linux",
			Platform:       "ubuntu",
			Arch:           "x86_64",
			CPUCores:       4,
			MemTotal:       8 << 30,
		},
	})
	sendMsg(model.AgentMessage{
		Type: "metrics",
		Metrics: &model.MetricSnapshot{
			Timestamp:   time.Now().Unix(),
			CPUPercent:  23.5,
			MemUsed:     2 << 30,
			MemTotal:    8 << 30,
			MemPercent:  25.0,
			DiskPercent: 42.1,
			NetInSpeed:  102400,
			NetOutSpeed: 51200,
			NetInTotal:  100000,
			NetOutTotal: 200000,
			Uptime:      3600,
		},
	})
	sendMsg(model.AgentMessage{
		Type: "metrics",
		Metrics: &model.MetricSnapshot{
			Timestamp:   time.Now().Unix(),
			CPUPercent:  23.5,
			MemUsed:     2 << 30,
			MemTotal:    8 << 30,
			MemPercent:  25.0,
			DiskPercent: 42.1,
			NetInSpeed:  102400,
			NetOutSpeed: 51200,
			NetInTotal:  160000,
			NetOutTotal: 240000,
			Uptime:      3602,
		},
	})

	// Wait briefly for server goroutine to ingest.
	time.Sleep(150 * time.Millisecond)

	// 6. Verify /api/nodes shows node online with metrics and live traffic delta (60k + 40k = 100k = 10%)
	resp, err = client.Get(ts.URL + "/api/nodes")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("list nodes: %v %v", resp.StatusCode, err)
	}
	var listResp struct {
		Nodes []model.NodeOverview `json:"nodes"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listResp)
	resp.Body.Close()

	if len(listResp.Nodes) != 1 || !listResp.Nodes[0].Online || listResp.Nodes[0].Latest == nil {
		t.Fatalf("expected 1 online node with metrics, got %+v", listResp.Nodes)
	}
	if listResp.Nodes[0].Latest.CPUPercent != 23.5 {
		t.Fatalf("unexpected cpu: %v", listResp.Nodes[0].Latest.CPUPercent)
	}
	if tr := listResp.Nodes[0].Traffic; tr.UsedTotal != 100000 || tr.RemainingBytes != 900000 || tr.UsedPercent != 10 {
		t.Fatalf("unexpected live traffic stats: %+v", tr)
	}

	// 7. Verify /api/nodes/{id}/metrics returns persisted history
	resp, err = client.Get(ts.URL + "/api/nodes/" + created.ID + "/metrics?range=1h")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("query metrics: %v %v", resp.StatusCode, err)
	}
	var histResp struct {
		Points []model.MetricSnapshot `json:"points"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&histResp)
	resp.Body.Close()
	if len(histResp.Points) != 1 {
		t.Fatalf("expected 1 persisted point, got %d", len(histResp.Points))
	}

	// 7b. Trigger remote agent update over WebSocket and verify agent receives {"type":"update"}
	resp, err = client.Post(ts.URL+"/api/admin/nodes/"+created.ID+"/update", "application/json", nil)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("trigger node update failed: %v %v", resp.StatusCode, err)
	}
	resp.Body.Close()

	gotUpdate := false
	readCtx, readCancel := context.WithTimeout(ctx, 2*time.Second)
	defer readCancel()
	for i := 0; i < 4; i++ {
		_, raw, rerr := conn.Read(readCtx)
		if rerr != nil {
			break
		}
		var srvMsg model.ServerMessage
		if json.Unmarshal(raw, &srvMsg) == nil && srvMsg.Type == "update" {
			gotUpdate = true
			break
		}
	}
	if !gotUpdate {
		t.Fatalf("expected agent WebSocket to receive update command")
	}

	// 8. Logout and verify admin route rejects unauthenticated access
	resp, err = client.Post(ts.URL+"/api/auth/logout", "application/json", bytes.NewReader(nil))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("logout failed: %v", err)
	}
	resp.Body.Close()

	resp, err = client.Get(ts.URL + "/api/admin/nodes")
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %v", resp.StatusCode)
	}
	resp.Body.Close()

	// Verify anonymous /api/nodes redacts hostname, public IPs and private note while keeping billing public
	resp, err = client.Get(ts.URL + "/api/nodes")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("anon list nodes failed: %v %v", resp.StatusCode, err)
	}
	var anonList struct {
		Nodes []model.NodeOverview `json:"nodes"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&anonList)
	resp.Body.Close()
	if len(anonList.Nodes) != 1 || anonList.Nodes[0].Note != "" ||
		anonList.Nodes[0].Billing.Price != 29.9 || anonList.Nodes[0].Billing.ExpiresAt != 1900000000 ||
		(anonList.Nodes[0].HostInfo != nil && (anonList.Nodes[0].HostInfo.Hostname != "" ||
			anonList.Nodes[0].HostInfo.PublicIPv4 != "" ||
			anonList.Nodes[0].HostInfo.PublicIPv6 != "")) {
		t.Fatalf("expected hostname, note and public IPs redacted while billing remains visible, got %+v", anonList.Nodes)
	}

	// 9. Verify /install-agent.sh and /downloads allowlist
	resp, err = client.Get(ts.URL + "/install-agent.sh")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("install-agent.sh failed: status=%v err=%v", resp.StatusCode, err)
	}
	scriptBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(scriptBytes), "pharos-agent") {
		t.Fatalf("unexpected install script body")
	}

	resp, err = client.Get(ts.URL + "/downloads/invalid-file")
	if err != nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown download, got %v", resp.StatusCode)
	}
	resp.Body.Close()

	_ = conn.Close(websocket.StatusNormalClosure, "done")
}
