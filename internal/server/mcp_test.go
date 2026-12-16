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
	"strings"
	"testing"
	"testing/fstest"

	"github.com/xiaoxura/pharos/internal/model"
	"github.com/xiaoxura/pharos/internal/store"
)

func setupMCPTestServer(t *testing.T) (*Server, *store.Store, string, string) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "pharos.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	if _, err := st.SetupAdmin(ctx, "admin", "secret123", "Pharos Test", "https://probe.example.com"); err != nil {
		t.Fatalf("setup admin: %v", err)
	}
	readTok, err := st.CreateMCPToken(ctx, "readonly-bot", model.MCPScopeRead)
	if err != nil {
		t.Fatalf("create read token: %v", err)
	}
	adminTok, err := st.CreateMCPToken(ctx, "admin-bot", model.MCPScopeAdmin)
	if err != nil {
		t.Fatalf("create admin token: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(st, logger, fstest.MapFS{"index.html": {Data: []byte("<html></html>")}})
	return srv, st, readTok.Token, adminTok.Token
}

func doMCP(t *testing.T, srv *Server, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://probe.example.com/mcp", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

func TestMCPAuthAndToggle(t *testing.T) {
	srv, st, readTok, _ := setupMCPTestServer(t)

	// Missing token -> 401
	rec := doMCP(t, srv, "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// Bad token -> 401
	rec = doMCP(t, srv, "phm_invalid", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 with bad token, got %d", rec.Code)
	}

	// Disable MCP -> 403
	if err := st.SetMCPEnabled(context.Background(), false); err != nil {
		t.Fatalf("disable mcp: %v", err)
	}
	rec = doMCP(t, srv, readTok, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when MCP disabled, got %d", rec.Code)
	}

	// Re-enable -> 200
	if err := st.SetMCPEnabled(context.Background(), true); err != nil {
		t.Fatalf("enable mcp: %v", err)
	}
	rec = doMCP(t, srv, readTok, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2025-03-26"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on initialize, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Mcp-Session-Id") == "" {
		t.Fatalf("expected Mcp-Session-Id header on initialize")
	}

	// Notification -> 202 Accepted
	rec = doMCP(t, srv, readTok, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for notification, got %d", rec.Code)
	}
}

func TestMCPScopeEnforcementAndCRUD(t *testing.T) {
	srv, _, readTok, adminTok := setupMCPTestServer(t)

	// Read token only sees read-only tools.
	rec := doMCP(t, srv, readTok, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	if rec.Code != http.StatusOK {
		t.Fatalf("tools/list read failed: %d", rec.Code)
	}
	var readList struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &readList); err != nil {
		t.Fatalf("decode tools/list: %v", err)
	}
	for _, tool := range readList.Result.Tools {
		if tool.Name == "create_node" || tool.Name == "delete_node" {
			t.Fatalf("read token should not list admin tool %s", tool.Name)
		}
	}

	// Read token attempting to call admin tool directly must be denied.
	rec = doMCP(t, srv, readTok, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "create_node",
			"arguments": map[string]any{"name": "Hack"},
		},
	})
	var callResp struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &callResp); err != nil {
		t.Fatalf("decode callResp: %v", err)
	}
	if !callResp.Result.IsError || !strings.Contains(callResp.Result.Content[0].Text, "Permission denied") {
		t.Fatalf("expected permission denied error, got %+v", callResp.Result)
	}

	// Admin token creates a node with billing + traffic quota.
	rec = doMCP(t, srv, adminTok, map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "create_node",
			"arguments": map[string]any{
				"name":             "HK-Edge-01",
				"group_name":       "HongKong",
				"region":           "HK",
				"traffic_limit_gb": 500,
				"billing_price":    29.9,
				"billing_currency": "CNY",
				"billing_cycle":    "monthly",
				"expires_at":       "2027-06-01",
			},
		},
	})
	if err := json.Unmarshal(rec.Body.Bytes(), &callResp); err != nil {
		t.Fatalf("decode create_node: %v", err)
	}
	if callResp.Result.IsError {
		t.Fatalf("create_node failed: %s", callResp.Result.Content[0].Text)
	}
	var createdPayload struct {
		Node   model.Node        `json:"node"`
		Deploy map[string]string `json:"deploy"`
	}
	if err := json.Unmarshal([]byte(callResp.Result.Content[0].Text), &createdPayload); err != nil {
		t.Fatalf("parse create_node content: %v", err)
	}
	if createdPayload.Node.ID == "" || !strings.Contains(createdPayload.Deploy["install_command"], "https://probe.example.com/install-agent.sh") || !strings.Contains(createdPayload.Deploy["install_command"], "--host probe.example.com --port 443 --tls") {
		t.Fatalf("unexpected create_node payload: %+v", createdPayload)
	}

	// Partial update_node should preserve region and billing while updating note.
	rec = doMCP(t, srv, adminTok, map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "update_node",
			"arguments": map[string]any{
				"node_id": "HK-Edge-01",
				"note":    "Updated via MCP",
			},
		},
	})
	if err := json.Unmarshal(rec.Body.Bytes(), &callResp); err != nil || callResp.Result.IsError {
		t.Fatalf("update_node failed: %s", rec.Body.String())
	}
	var updatedNode model.Node
	if err := json.Unmarshal([]byte(callResp.Result.Content[0].Text), &updatedNode); err != nil {
		t.Fatalf("parse updatedNode: %v", err)
	}
	if updatedNode.Region != "HK" || updatedNode.Note != "Updated via MCP" || updatedNode.Billing.Price != 29.9 {
		t.Fatalf("partial update did not preserve fields: %+v", updatedNode)
	}

	// Read token can read cluster summary & resources.
	rec = doMCP(t, srv, readTok, map[string]any{
		"jsonrpc": "2.0",
		"id":      5,
		"method":  "resources/read",
		"params":  map[string]any{"uri": "pharos://summary"},
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "HK-Edge-01") {
		t.Fatalf("resources/read summary unexpected: %s", rec.Body.String())
	}

	// delete_node without confirm=true must be refused.
	rec = doMCP(t, srv, adminTok, map[string]any{
		"jsonrpc": "2.0",
		"id":      6,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "delete_node",
			"arguments": map[string]any{"node_id": createdPayload.Node.ID, "confirm": false},
		},
	})
	if err := json.Unmarshal(rec.Body.Bytes(), &callResp); err != nil || !callResp.Result.IsError {
		t.Fatalf("expected delete_node without confirm to fail")
	}

	// delete_node with confirm=true succeeds.
	rec = doMCP(t, srv, adminTok, map[string]any{
		"jsonrpc": "2.0",
		"id":      7,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "delete_node",
			"arguments": map[string]any{"node_id": createdPayload.Node.ID, "confirm": true},
		},
	})
	if err := json.Unmarshal(rec.Body.Bytes(), &callResp); err != nil || callResp.Result.IsError {
		t.Fatalf("expected delete_node with confirm=true to succeed, got %s", rec.Body.String())
	}
}

func TestMCPAlertsAndIncidentsTools(t *testing.T) {
	srv, st, readTok, adminTok := setupMCPTestServer(t)
	ctx := context.Background()

	node, err := st.CreateNode(ctx, store.NodeUpsertInput{Name: "ops-node"})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	_, _ = st.CreateAlert(ctx, model.AlertEvent{
		NodeID: node.ID, NodeName: node.Name, Kind: "cpu", Severity: "warning",
		Title: "CPU high", Message: "92%",
	})

	// Read token can list alerts and incidents, but cannot create incidents.
	rec := doMCP(t, srv, readTok, map[string]any{
		"jsonrpc": "2.0", "id": 10, "method": "tools/call",
		"params": map[string]any{"name": "list_alerts", "arguments": map[string]any{"status": "firing"}},
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "CPU high") {
		t.Fatalf("list_alerts failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = doMCP(t, srv, readTok, map[string]any{
		"jsonrpc": "2.0", "id": 11, "method": "tools/call",
		"params": map[string]any{"name": "create_incident", "arguments": map[string]any{"title": "Nope"}},
	})
	if !strings.Contains(rec.Body.String(), "Permission denied") {
		t.Fatalf("read token should not be allowed to call create_incident: %s", rec.Body.String())
	}

	// Admin token creates a maintenance window, lists it, updates it, and deletes it.
	rec = doMCP(t, srv, adminTok, map[string]any{
		"jsonrpc": "2.0", "id": 12, "method": "tools/call",
		"params": map[string]any{
			"name": "create_incident",
			"arguments": map[string]any{
				"title": "Kernel upgrade", "kind": "maintenance", "level": "warning", "active": true,
			},
		},
	})
	var callResp struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &callResp); err != nil || callResp.Result.IsError {
		t.Fatalf("create_incident failed: %s", rec.Body.String())
	}
	var createdInc model.Incident
	if err := json.Unmarshal([]byte(callResp.Result.Content[0].Text), &createdInc); err != nil || createdInc.ID == "" {
		t.Fatalf("decode created incident: %v %s", err, callResp.Result.Content[0].Text)
	}

	rec = doMCP(t, srv, readTok, map[string]any{
		"jsonrpc": "2.0", "id": 13, "method": "tools/call",
		"params": map[string]any{"name": "list_incidents", "arguments": map[string]any{}},
	})
	if err := json.Unmarshal(rec.Body.Bytes(), &callResp); err != nil || callResp.Result.IsError {
		t.Fatalf("list_incidents failed: %s", rec.Body.String())
	}
	if !strings.Contains(callResp.Result.Content[0].Text, "Kernel upgrade") || !strings.Contains(callResp.Result.Content[0].Text, `"under_maintenance": true`) {
		t.Fatalf("list_incidents unexpected: %s", callResp.Result.Content[0].Text)
	}

	rec = doMCP(t, srv, adminTok, map[string]any{
		"jsonrpc": "2.0", "id": 14, "method": "tools/call",
		"params": map[string]any{
			"name":      "update_incident",
			"arguments": map[string]any{"incident_id": createdInc.ID, "active": false},
		},
	})
	if err := json.Unmarshal(rec.Body.Bytes(), &callResp); err != nil || callResp.Result.IsError {
		t.Fatalf("update_incident failed: %s", rec.Body.String())
	}

	rec = doMCP(t, srv, adminTok, map[string]any{
		"jsonrpc": "2.0", "id": 15, "method": "tools/call",
		"params": map[string]any{
			"name":      "delete_incident",
			"arguments": map[string]any{"incident_id": createdInc.ID},
		},
	})
	if err := json.Unmarshal(rec.Body.Bytes(), &callResp); err != nil || callResp.Result.IsError {
		t.Fatalf("delete_incident failed: %s", rec.Body.String())
	}
}
