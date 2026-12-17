package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
	"github.com/xiaoxura/pharos/internal/store"
	"github.com/xiaoxura/pharos/internal/version"
)

const (
	mcpDefaultProtocolVersion = "2025-03-26"
	mcpMaxBodyBytes           = 1 << 20
)

var mcpSupportedVersions = map[string]bool{
	"2024-11-05": true,
	"2025-03-26": true,
	"2025-06-18": true,
}

type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type mcpToolAnnotations struct {
	ReadOnlyHint    bool `json:"readOnlyHint"`
	DestructiveHint bool `json:"destructiveHint"`
	IdempotentHint  bool `json:"idempotentHint"`
	OpenWorldHint   bool `json:"openWorldHint"`
}

type mcpToolDef struct {
	Name        string             `json:"name"`
	Description string             `json:"description"`
	InputSchema map[string]any     `json:"inputSchema"`
	Annotations mcpToolAnnotations `json:"annotations"`
	adminOnly   bool
}

type mcpResourceDef struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description"`
	MimeType    string `json:"mimeType"`
}

type mcpPromptDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Arguments   []mcpPromptArg `json:"arguments,omitempty"`
}

type mcpPromptArg struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Required    bool   `json:"required,omitempty"`
}

func isAllowedMCPOrigin(origin string, r *http.Request) bool {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	host := strings.ToLower(u.Hostname())
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	// Only reflect CORS for same-origin or local MCP inspector; avoid wildcard '*' to block random websites probing localhost.
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && isAllowedMCPOrigin(origin, r) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Methods", "POST, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, X-API-Key, Content-Type, Accept, Mcp-Session-Id, MCP-Protocol-Version")
		w.Header().Set("Access-Control-Expose-Headers", "Mcp-Session-Id")
	}

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	init, err := s.store.IsInitialized(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	if !init {
		writeError(w, http.StatusConflict, "system not initialized")
		return
	}

	cfg, err := s.store.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	if !cfg.MCPEnabled {
		writeError(w, http.StatusForbidden, "MCP server is disabled in settings")
		return
	}

	rawToken := extractMCPToken(r)
	tokenRec, ok, err := s.store.VerifyMCPToken(r.Context(), rawToken)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to verify MCP token")
		return
	}
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="pharos-mcp"`)
		writeError(w, http.StatusUnauthorized, "valid MCP Bearer token required")
		return
	}

	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Allow", "POST, DELETE, OPTIONS")
		writeError(w, http.StatusMethodNotAllowed, "server-initiated SSE stream is not offered; use POST /mcp")
		return
	case http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodPost:
		// continue below
	default:
		w.Header().Set("Allow", "POST, DELETE, OPTIONS")
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, mcpMaxBodyBytes+1))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &jsonRPCError{Code: -32700, Message: "failed to read request body"},
		})
		return
	}
	if len(body) > mcpMaxBodyBytes {
		writeJSON(w, http.StatusRequestEntityTooLarge, jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &jsonRPCError{Code: -32600, Message: "request body too large"},
		})
		return
	}

	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		writeJSON(w, http.StatusBadRequest, jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &jsonRPCError{Code: -32700, Message: "empty request body"},
		})
		return
	}

	baseURL := cfg.PublicURL
	if baseURL == "" {
		baseURL = s.requestBaseURL(r)
	}
	sessionID := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))

	// Handle JSON-RPC batch array if sent by client.
	if strings.HasPrefix(trimmed, "[") {
		var reqs []jsonRPCRequest
		if err := json.Unmarshal([]byte(trimmed), &reqs); err != nil || len(reqs) == 0 {
			writeJSON(w, http.StatusBadRequest, jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &jsonRPCError{Code: -32700, Message: "invalid JSON-RPC batch"},
			})
			return
		}
		responses := make([]jsonRPCResponse, 0, len(reqs))
		for _, req := range reqs {
			resp, newSID := s.dispatchMCPRequest(r.Context(), req, tokenRec, baseURL, sessionID)
			if newSID != "" {
				sessionID = newSID
			}
			if resp != nil {
				responses = append(responses, *resp)
			}
		}
		if sessionID != "" {
			w.Header().Set("Mcp-Session-Id", sessionID)
		}
		if len(responses) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeJSON(w, http.StatusOK, responses)
		return
	}

	var req jsonRPCRequest
	if err := json.Unmarshal([]byte(trimmed), &req); err != nil {
		writeJSON(w, http.StatusBadRequest, jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &jsonRPCError{Code: -32700, Message: "parse error: " + err.Error()},
		})
		return
	}

	resp, newSID := s.dispatchMCPRequest(r.Context(), req, tokenRec, baseURL, sessionID)
	if newSID != "" {
		w.Header().Set("Mcp-Session-Id", newSID)
	} else if sessionID != "" {
		w.Header().Set("Mcp-Session-Id", sessionID)
	}
	if resp == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func extractMCPToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if key := strings.TrimSpace(r.Header.Get("X-API-Key")); key != "" {
		return key
	}
	return ""
}

// requestBaseURL derives the externally visible base URL when public_url is unset.
// X-Forwarded-* headers are only honoured from configured trusted proxies, since
// the result is embedded in root install commands that carry node tokens.
func (s *Server) requestBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	host := r.Host
	if s.isTrustedProxy(r.RemoteAddr) {
		if p := forwardedProto(r); p == "http" || p == "https" {
			scheme = p
		}
		if xfHost := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); xfHost != "" {
			if first, _, _ := strings.Cut(xfHost, ","); strings.TrimSpace(first) != "" {
				host = strings.TrimSpace(first)
			}
		}
	}
	if host == "" {
		host = "127.0.0.1:28080"
	}
	return scheme + "://" + host
}

func isNotification(id json.RawMessage) bool {
	s := strings.TrimSpace(string(id))
	return s == "" || s == "null"
}

func randomMCPSessionID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Server) dispatchMCPRequest(ctx context.Context, req jsonRPCRequest, tok model.MCPToken, baseURL, sessionID string) (*jsonRPCResponse, string) {
	if req.JSONRPC != "" && req.JSONRPC != "2.0" {
		if isNotification(req.ID) {
			return nil, ""
		}
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &jsonRPCError{Code: -32600, Message: "jsonrpc must be 2.0"},
		}, ""
	}

	// Handle notifications cleanly (no response body).
	if strings.HasPrefix(req.Method, "notifications/") {
		return nil, ""
	}

	if isNotification(req.ID) {
		return nil, ""
	}

	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		proto := mcpDefaultProtocolVersion
		if mcpSupportedVersions[params.ProtocolVersion] {
			proto = params.ProtocolVersion
		}
		newSID := sessionID
		if newSID == "" {
			newSID = randomMCPSessionID()
		}
		scopeNote := "read-only (monitoring & inspection)"
		if tok.Scope == model.MCPScopeAdmin {
			scopeNote = "admin (full read + node/probe/settings management)"
		}
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": proto,
				"capabilities": map[string]any{
					"tools":     map[string]any{"listChanged": false},
					"resources": map[string]any{"subscribe": false, "listChanged": false},
					"prompts":   map[string]any{"listChanged": false},
				},
				"serverInfo": map[string]any{
					"name":    "pharos",
					"version": version.Version,
				},
				"instructions": fmt.Sprintf(
					"Pharos server probe & VPS fleet manager. Connected with token %q (%s scope). "+
						"Start with get_cluster_summary or list_nodes for a quick fleet overview. "+
						"Use get_node_detail / get_node_metrics / get_node_probes for deeper diagnostics.",
					tok.Name, scopeNote,
				),
			},
		}, newSID

	case "ping":
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{},
		}, ""

	case "tools/list":
		allTools := mcpToolCatalog()
		visible := make([]mcpToolDef, 0, len(allTools))
		for _, t := range allTools {
			if t.adminOnly && tok.Scope != model.MCPScopeAdmin {
				continue
			}
			visible = append(visible, t)
		}
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": visible},
		}, ""

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.Name) == "" {
			return &jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &jsonRPCError{Code: -32602, Message: "invalid tools/call params"},
			}, ""
		}
		result, isErr := s.callMCPTool(ctx, params.Name, params.Arguments, tok, baseURL)
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{
					{
						"type": "text",
						"text": result,
					},
				},
				"isError": isErr,
			},
		}, ""

	case "resources/list":
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"resources": []mcpResourceDef{
					{
						URI:         "pharos://summary",
						Name:        "Cluster Health Summary",
						Description: "Live cluster overview: online/offline counts, resource averages, billing summary, and active warnings.",
						MimeType:    "application/json",
					},
					{
						URI:         "pharos://nodes",
						Name:        "All Monitored Nodes",
						Description: "Live status, hardware specs, latest metrics, monthly traffic quota, and billing info for every node.",
						MimeType:    "application/json",
					},
					{
						URI:         "pharos://probes",
						Name:        "Network Probe Targets",
						Description: "Configured TCPing and HTTP network probe targets pushed to agents.",
						MimeType:    "application/json",
					},
				},
			},
		}, ""

	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.URI == "" {
			return &jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &jsonRPCError{Code: -32602, Message: "uri is required"},
			}, ""
		}
		text, err := s.readMCPResource(ctx, params.URI)
		if err != nil {
			return &jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &jsonRPCError{Code: -32002, Message: err.Error()},
			}, ""
		}
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"contents": []map[string]any{
					{
						"uri":      params.URI,
						"mimeType": "application/json",
						"text":     text,
					},
				},
			},
		}, ""

	case "prompts/list":
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"prompts": []mcpPromptDef{
					{
						Name:        "cluster_health_audit",
						Description: "Run a comprehensive health, traffic quota, billing expiry, and network latency audit across all Pharos nodes.",
						Arguments: []mcpPromptArg{
							{
								Name:        "range",
								Description: "Lookback window for metrics and probes: 1h, 6h, 24h, or 7d (default: 24h)",
								Required:    false,
							},
						},
					},
				},
			},
		}, ""

	case "prompts/get":
		var params struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.Name == "" {
			return &jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &jsonRPCError{Code: -32602, Message: "prompt name is required"},
			}, ""
		}
		if params.Name != "cluster_health_audit" {
			return &jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &jsonRPCError{Code: -32602, Message: "unknown prompt: " + params.Name},
			}, ""
		}
		rng := params.Arguments["range"]
		if rng == "" {
			rng = "24h"
		}
		promptText := fmt.Sprintf(
			"Please audit my Pharos server fleet over the last %s:\n"+
				"1. Call `get_cluster_summary` and `list_nodes` to inspect online status, resource usage, monthly traffic quotas, and upcoming VPS renewals.\n"+
				"2. For any node with high CPU/memory/disk, high traffic usage (>=80%%), or probe issues, call `get_node_metrics` and `get_node_probes` (range=%q).\n"+
				"3. Produce a concise report grouped by: Critical Issues, Warnings (traffic / expiry / packet loss), Cost Overview, and Recommended Actions.",
			rng, rng,
		)
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"description": "Pharos server fleet health audit",
				"messages": []map[string]any{
					{
						"role": "user",
						"content": map[string]any{
							"type": "text",
							"text": promptText,
						},
					},
				},
			},
		}, ""

	default:
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &jsonRPCError{Code: -32601, Message: "method not found: " + req.Method},
		}, ""
	}
}

func mcpToolCatalog() []mcpToolDef {
	readAnn := mcpToolAnnotations{ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: false}
	writeAnn := mcpToolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: false, OpenWorldHint: false}
	updateAnn := mcpToolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: false}
	deleteAnn := mcpToolAnnotations{ReadOnlyHint: false, DestructiveHint: true, IdempotentHint: true, OpenWorldHint: false}

	return []mcpToolDef{
		{
			Name:        "get_cluster_summary",
			Description: "Get a one-shot overview of the entire Pharos fleet: online/offline counts, average CPU/memory, total real-time bandwidth, monthly/annual cost breakdown by currency, and automatic alerts (offline nodes, >=80% monthly traffic, expiring VPS, high resource usage, probe packet loss).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			Annotations: readAnn,
		},
		{
			Name:        "list_nodes",
			Description: "List monitored server nodes with live status, specs, CPU/memory/disk/temperature/disk-IO/network metrics, monthly traffic quota usage, public IPv4/IPv6, and billing info.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"group":       map[string]any{"type": "string", "description": "Filter by node group name (exact, case-insensitive)"},
					"region":      map[string]any{"type": "string", "description": "Filter by ISO region code, e.g. CN, HK, JP, US, SG"},
					"online_only": map[string]any{"type": "boolean", "description": "When true, only return online nodes"},
					"search":      map[string]any{"type": "string", "description": "Substring search against node name, ID, group, region, hostname, or note"},
				},
			},
			Annotations: readAnn,
		},
		{
			Name:        "get_node_detail",
			Description: "Get detailed live status, host hardware/network metadata, traffic quota stats, billing info, and recent 1h probe summary for a single node (lookup by node_id or node name).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"node_id": map[string]any{"type": "string", "description": "Node ID (preferred) or node name"},
					"name":    map[string]any{"type": "string", "description": "Alternative lookup by node name if node_id is not provided"},
				},
			},
			Annotations: readAnn,
		},
		{
			Name:        "get_node_metrics",
			Description: "Query historical CPU, memory, disk, disk I/O, temperature, load, and network bandwidth time-series metrics for a node with precomputed avg/max summary statistics.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"node_id":    map[string]any{"type": "string", "description": "Node ID or node name"},
					"range":      map[string]any{"type": "string", "enum": []string{"1h", "6h", "24h", "7d"}, "description": "Time range (default: 1h)"},
					"max_points": map[string]any{"type": "integer", "minimum": 0, "maximum": 300, "description": "Maximum time-series points to return (0 returns summary only, default: 60)"},
				},
				"required": []string{"node_id"},
			},
			Annotations: readAnn,
		},
		{
			Name:        "get_node_probes",
			Description: "Query network latency (ms) and packet loss (%) probe results for a node across all configured TCPing/HTTP probe targets.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"node_id":        map[string]any{"type": "string", "description": "Node ID or node name"},
					"range":          map[string]any{"type": "string", "enum": []string{"1h", "6h", "24h", "7d"}, "description": "Time range (default: 1h)"},
					"include_points": map[string]any{"type": "boolean", "description": "Include raw probe points in addition to per-target summary (default: false)"},
				},
				"required": []string{"node_id"},
			},
			Annotations: readAnn,
		},
		{
			Name:        "list_probes",
			Description: "List all configured network latency/loss probe targets (TCPing / HTTP).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			Annotations: readAnn,
		},
		{
			Name:        "get_settings",
			Description: "Get Pharos controller settings (site name, public dashboard visibility, metric retention days, MCP enabled state) and version.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			Annotations: readAnn,
		},

		// --- Admin tools ---
		{
			Name:        "create_node",
			Description: "Register a new monitored server node and return its ID and ready-to-run one-click agent install command.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":                map[string]any{"type": "string", "description": "Display name for the server (1-80 chars)"},
					"group_name":          map[string]any{"type": "string", "description": "Optional group name, e.g. HK, JP, Production"},
					"region":              map[string]any{"type": "string", "description": "Optional ISO country/region code (e.g. HK, JP, US, SG); leave empty for auto-detection by public IP"},
					"tags":                map[string]any{"type": "string", "description": "Optional public tags / route labels (comma-separated, e.g. CN2 GIA, 1Gbps), visible to guests"},
					"note":                map[string]any{"type": "string", "description": "Private admin note (hidden from unauthenticated visitors)"},
					"hide_for_guest":      map[string]any{"type": "boolean", "description": "Hide this node from unauthenticated visitors"},
					"bandwidth_in_mbps":   map[string]any{"type": "integer", "minimum": 0, "description": "Optional inbound/download bandwidth spec in Mbps (0 = unset)"},
					"bandwidth_out_mbps":  map[string]any{"type": "integer", "minimum": 0, "description": "Optional outbound/upload bandwidth spec in Mbps (0 = unset)"},
					"sort_order":          map[string]any{"type": "integer", "description": "Display sort order (smaller appears first)"},
					"traffic_limit_gb":    map[string]any{"type": "number", "description": "Monthly traffic quota in GiB (0 = unlimited)"},
					"traffic_limit_bytes": map[string]any{"type": "integer", "description": "Exact monthly traffic quota in bytes (overrides traffic_limit_gb if set)"},
					"traffic_mode":        map[string]any{"type": "string", "enum": []string{"both", "out", "in", "max"}, "description": "Traffic billing mode (default: both)"},
					"traffic_reset_day":         map[string]any{"type": "integer", "minimum": 0, "maximum": 31, "description": "Day of month when traffic resets or adds quota (1-31), or 0 for never reset / fixed cumulative (default: 1)"},
					"traffic_monthly_add_gb":    map[string]any{"type": "number", "description": "When >0 with traffic_reset_day 1-31: never reset used traffic; add this GiB to quota each month on reset_day"},
					"traffic_monthly_add_bytes": map[string]any{"type": "integer", "description": "Exact monthly rollover addition in bytes (overrides traffic_monthly_add_gb)"},
					"billing_price":       map[string]any{"type": "number", "description": "Renewal price amount"},
					"billing_currency":    map[string]any{"type": "string", "enum": []string{"CNY", "USD", "EUR", "HKD", "JPY"}, "description": "Currency code (default: CNY)"},
					"billing_cycle":       map[string]any{"type": "string", "enum": []string{"", "monthly", "quarterly", "semiannual", "annual", "onetime"}, "description": "Billing renewal cycle"},
					"billing_auto_renew":  map[string]any{"type": "boolean", "description": "Auto-advance expiration date by billing cycle when due"},
					"expires_at":          map[string]any{"type": "string", "description": "Expiration date as YYYY-MM-DD, RFC3339, or Unix seconds (empty or 0 = none)"},
				},
				"required": []string{"name"},
			},
			Annotations: writeAnn,
			adminOnly:   true,
		},
		{
			Name:        "update_node",
			Description: "Update an existing node's metadata, traffic quota/calibration, or billing/expiry info. Only provided fields are modified (partial update).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"node_id":              map[string]any{"type": "string", "description": "Node ID or node name"},
					"name":                 map[string]any{"type": "string"},
					"group_name":           map[string]any{"type": "string"},
					"region":               map[string]any{"type": "string", "description": "ISO region code or empty string for auto-detection"},
					"tags":                 map[string]any{"type": "string", "description": "Public tags / route labels (comma-separated)"},
					"note":                 map[string]any{"type": "string"},
					"hide_for_guest":       map[string]any{"type": "boolean", "description": "Hide this node from unauthenticated visitors"},
					"bandwidth_in_mbps":    map[string]any{"type": "integer", "minimum": 0, "description": "Inbound bandwidth spec in Mbps (0 = unset)"},
					"bandwidth_out_mbps":   map[string]any{"type": "integer", "minimum": 0, "description": "Outbound bandwidth spec in Mbps (0 = unset)"},
					"sort_order":           map[string]any{"type": "integer"},
					"traffic_limit_gb":     map[string]any{"type": "number", "description": "Monthly traffic quota in GiB (0 = unlimited)"},
					"traffic_limit_bytes":  map[string]any{"type": "integer"},
					"traffic_mode":         map[string]any{"type": "string", "enum": []string{"both", "out", "in", "max"}},
					"traffic_reset_day":         map[string]any{"type": "integer", "minimum": 0, "maximum": 31, "description": "1-31 for monthly reset/rollover day, or 0 for never reset / fixed cumulative"},
					"traffic_monthly_add_gb":    map[string]any{"type": "number", "description": "Monthly rollover quota addition in GiB (0 = standard monthly reset)"},
					"traffic_monthly_add_bytes": map[string]any{"type": "integer"},
					"calibrate_used_gb":    map[string]any{"type": "number", "description": "Calibrate current cycle traffic usage to this GiB value"},
					"calibrate_used_bytes": map[string]any{"type": "integer"},
					"reset_cycle_usage":    map[string]any{"type": "boolean", "description": "Reset current billing cycle usage counters to 0"},
					"billing_price":        map[string]any{"type": "number"},
					"billing_currency":     map[string]any{"type": "string", "enum": []string{"CNY", "USD", "EUR", "HKD", "JPY"}},
					"billing_cycle":        map[string]any{"type": "string", "enum": []string{"", "monthly", "quarterly", "semiannual", "annual", "onetime"}},
					"billing_auto_renew":   map[string]any{"type": "boolean"},
					"expires_at":           map[string]any{"type": "string", "description": "Expiration date as YYYY-MM-DD, RFC3339, Unix seconds, or empty to clear"},
				},
				"required": []string{"node_id"},
			},
			Annotations: updateAnn,
			adminOnly:   true,
		},
		{
			Name:        "delete_node",
			Description: "Permanently delete a node and all of its stored metrics/probe history. Requires confirm=true.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"node_id": map[string]any{"type": "string", "description": "Node ID (exact ID required for safety)"},
					"confirm": map[string]any{"type": "boolean", "description": "Must be set to true to confirm deletion"},
				},
				"required": []string{"node_id", "confirm"},
			},
			Annotations: deleteAnn,
			adminOnly:   true,
		},
		{
			Name:        "get_node_deploy_command",
			Description: "Get the one-click install-agent.sh command and agent config.yml snippet for deploying the Pharos agent onto a node.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"node_id":    map[string]any{"type": "string", "description": "Node ID or node name"},
					"server_url": map[string]any{"type": "string", "description": "Optional public controller URL (e.g. https://probe.example.com); defaults to current request origin"},
				},
				"required": []string{"node_id"},
			},
			Annotations: readAnn,
			adminOnly:   true,
		},
		{
			Name:        "rotate_node_token",
			Description: "Rotate a node's agent authentication token and disconnect the existing agent connection. Requires confirm=true.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"node_id": map[string]any{"type": "string", "description": "Node ID"},
					"confirm": map[string]any{"type": "boolean", "description": "Must be set to true to confirm rotation"},
				},
				"required": []string{"node_id", "confirm"},
			},
			Annotations: writeAnn,
			adminOnly:   true,
		},
		{
			Name:        "trigger_node_update",
			Description: "Push an immediate self-update check command over WebSocket to a specific online node or all outdated online nodes.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"node_id": map[string]any{"type": "string", "description": "Node ID or name, or 'all' / omit to update all outdated online nodes"},
					"force":   map[string]any{"type": "boolean", "description": "When updating all nodes, send command even to nodes already matching controller version"},
				},
			},
			Annotations: writeAnn,
			adminOnly:   true,
		},
		{
			Name:        "list_alerts",
			Description: "List currently firing alerts and recent alert history (offline, CPU/mem/disk/temp, traffic, billing expiry, probe loss, TLS cert expiry).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"status": map[string]any{"type": "string", "enum": []string{"all", "firing", "resolved"}, "description": "Filter alert history by status (default: all)"},
					"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": 500, "description": "Maximum history records to return (default: 50)"},
				},
			},
			Annotations: readAnn,
		},
		{
			Name:        "list_incidents",
			Description: "List status page incidents, notices, and maintenance windows (maintenance windows pause alert evaluation).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"include_inactive": map[string]any{"type": "boolean", "description": "Include inactive or scheduled/ended items (default: true)"},
				},
			},
			Annotations: readAnn,
		},
		{
			Name:        "create_probe",
			Description: "Create a new network probe target (tcp, http, icmp, dns, or tls) and push it to all or selected online agents.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":          map[string]any{"type": "string", "description": "Probe display name, e.g. Cloudflare or TLS Check"},
					"type":          map[string]any{"type": "string", "enum": []string{"tcp", "http", "icmp", "dns", "tls"}, "description": "Probe protocol type"},
					"target":        map[string]any{"type": "string", "description": "host:port for tcp/tls, URL for http, host/IP for icmp, host[@dns] for dns"},
					"interval_sec":  map[string]any{"type": "integer", "minimum": 10, "maximum": 3600, "description": "Probe interval in seconds (default: 60)"},
					"enabled":       map[string]any{"type": "boolean", "description": "Whether the probe is enabled (default: true)"},
					"all_nodes":     map[string]any{"type": "boolean", "description": "Run on all nodes (default: true unless node_ids is provided)"},
					"node_ids":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Specific node IDs to run this probe on when all_nodes is false"},
					"expect_status": map[string]any{"type": "integer", "minimum": 0, "maximum": 599, "description": "HTTP only: expected status code (0 accepts <400)"},
					"keyword":       map[string]any{"type": "string", "description": "HTTP only: optional keyword required in response body"},
				},
				"required": []string{"name", "type", "target"},
			},
			Annotations: writeAnn,
			adminOnly:   true,
		},
		{
			Name:        "update_probe",
			Description: "Update an existing network probe target (partial update, including node assignment) and push changes to online agents.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"probe_id":      map[string]any{"type": "string", "description": "Probe target ID"},
					"name":          map[string]any{"type": "string"},
					"type":          map[string]any{"type": "string", "enum": []string{"tcp", "http", "icmp", "dns", "tls"}},
					"target":        map[string]any{"type": "string"},
					"interval_sec":  map[string]any{"type": "integer", "minimum": 10, "maximum": 3600},
					"enabled":       map[string]any{"type": "boolean"},
					"all_nodes":     map[string]any{"type": "boolean", "description": "Set true for all nodes, or false with node_ids for specific nodes"},
					"node_ids":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Assigned node IDs when scoped to specific nodes"},
					"expect_status": map[string]any{"type": "integer", "minimum": 0, "maximum": 599},
					"keyword":       map[string]any{"type": "string"},
				},
				"required": []string{"probe_id"},
			},
			Annotations: updateAnn,
			adminOnly:   true,
		},
		{
			Name:        "delete_probe",
			Description: "Delete a network probe target and its historical results, then push updated target list to agents.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"probe_id": map[string]any{"type": "string", "description": "Probe target ID"},
				},
				"required": []string{"probe_id"},
			},
			Annotations: deleteAnn,
			adminOnly:   true,
		},
		{
			Name:        "create_incident",
			Description: "Create a status page notice, incident, or maintenance window. Active maintenance windows pause all alert evaluation and notifications.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title":     map[string]any{"type": "string", "description": "Short title (1-120 chars)"},
					"message":   map[string]any{"type": "string", "description": "Detailed message"},
					"kind":      map[string]any{"type": "string", "enum": []string{"notice", "incident", "maintenance"}, "description": "Item kind (default: notice)"},
					"level":     map[string]any{"type": "string", "enum": []string{"info", "warning", "critical"}, "description": "Severity level (default: info)"},
					"starts_at": map[string]any{"type": "integer", "description": "Unix seconds when effective (0 = now)"},
					"ends_at":   map[string]any{"type": "integer", "description": "Unix seconds when ending (0 = open-ended)"},
					"active":    map[string]any{"type": "boolean", "description": "Whether enabled (default: true)"},
				},
				"required": []string{"title"},
			},
			Annotations: writeAnn,
			adminOnly:   true,
		},
		{
			Name:        "update_incident",
			Description: "Update or end an existing incident, notice, or maintenance window (partial update).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"incident_id": map[string]any{"type": "string", "description": "Incident ID"},
					"title":       map[string]any{"type": "string"},
					"message":     map[string]any{"type": "string"},
					"kind":        map[string]any{"type": "string", "enum": []string{"notice", "incident", "maintenance"}},
					"level":       map[string]any{"type": "string", "enum": []string{"info", "warning", "critical"}},
					"starts_at":   map[string]any{"type": "integer"},
					"ends_at":     map[string]any{"type": "integer"},
					"active":      map[string]any{"type": "boolean"},
				},
				"required": []string{"incident_id"},
			},
			Annotations: updateAnn,
			adminOnly:   true,
		},
		{
			Name:        "delete_incident",
			Description: "Delete an incident, notice, or maintenance window by ID.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"incident_id": map[string]any{"type": "string", "description": "Incident ID"},
				},
				"required": []string{"incident_id"},
			},
			Annotations: deleteAnn,
			adminOnly:   true,
		},
		{
			Name:        "update_settings",
			Description: "Update Pharos site settings (partial update: site_name, site_subtitle, public_url, public_view, default_view_mode, offline_threshold_sec, retention_days).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"site_name":             map[string]any{"type": "string"},
					"site_subtitle":         map[string]any{"type": "string", "description": "Optional homepage subtitle/announcement (empty to hide)"},
					"public_url":            map[string]any{"type": "string", "description": "External domain or IP URL used for agent deploy commands and MCP endpoints"},
					"public_view":           map[string]any{"type": "boolean"},
					"default_view_mode":     map[string]any{"type": "string", "enum": []string{"card", "table"}},
					"offline_threshold_sec": map[string]any{"type": "integer", "minimum": 10, "maximum": 300},
					"retention_days":        map[string]any{"type": "integer", "minimum": 1, "maximum": 365},
				},
			},
			Annotations: updateAnn,
			adminOnly:   true,
		},
	}
}

func (s *Server) callMCPTool(ctx context.Context, name string, rawArgs json.RawMessage, tok model.MCPToken, baseURL string) (string, bool) {
	// Verify tool exists and check scope.
	var def *mcpToolDef
	for _, t := range mcpToolCatalog() {
		if t.Name == name {
			cp := t
			def = &cp
			break
		}
	}
	if def == nil {
		return fmt.Sprintf("Unknown tool: %s", name), true
	}
	if def.adminOnly && tok.Scope != model.MCPScopeAdmin {
		return fmt.Sprintf("Permission denied: token %q has 'read' scope; an 'admin' scope token is required to call %s.", tok.Name, name), true
	}
	if len(strings.TrimSpace(string(rawArgs))) == 0 {
		rawArgs = json.RawMessage("{}")
	}

	var out any
	var err error

	switch name {
	case "get_cluster_summary":
		out, err = s.mcpBuildClusterSummary(ctx)
	case "list_nodes":
		out, err = s.mcpListNodes(ctx, rawArgs)
	case "get_node_detail":
		out, err = s.mcpGetNodeDetail(ctx, rawArgs)
	case "get_node_metrics":
		out, err = s.mcpGetNodeMetrics(ctx, rawArgs)
	case "get_node_probes":
		out, err = s.mcpGetNodeProbes(ctx, rawArgs)
	case "list_probes":
		out, err = s.mcpListProbes(ctx)
	case "get_settings":
		out, err = s.mcpGetSettings(ctx)
	case "list_alerts":
		out, err = s.mcpListAlerts(ctx, rawArgs)
	case "list_incidents":
		out, err = s.mcpListIncidents(ctx, rawArgs)
	case "create_node":
		out, err = s.mcpCreateNode(ctx, rawArgs, baseURL)
	case "update_node":
		out, err = s.mcpUpdateNode(ctx, rawArgs)
	case "delete_node":
		out, err = s.mcpDeleteNode(ctx, rawArgs)
	case "get_node_deploy_command":
		out, err = s.mcpGetNodeDeployCommand(ctx, rawArgs, baseURL)
	case "rotate_node_token":
		out, err = s.mcpRotateNodeToken(ctx, rawArgs, baseURL)
	case "trigger_node_update":
		out, err = s.mcpTriggerNodeUpdate(ctx, rawArgs)
	case "create_probe":
		out, err = s.mcpCreateProbe(ctx, rawArgs)
	case "update_probe":
		out, err = s.mcpUpdateProbe(ctx, rawArgs)
	case "delete_probe":
		out, err = s.mcpDeleteProbe(ctx, rawArgs)
	case "create_incident":
		out, err = s.mcpCreateIncident(ctx, rawArgs)
	case "update_incident":
		out, err = s.mcpUpdateIncident(ctx, rawArgs)
	case "delete_incident":
		out, err = s.mcpDeleteIncident(ctx, rawArgs)
	case "update_settings":
		out, err = s.mcpUpdateSettings(ctx, rawArgs)
	default:
		return fmt.Sprintf("Unknown tool: %s", name), true
	}

	if err != nil {
		return err.Error(), true
	}
	b, mErr := json.MarshalIndent(out, "", "  ")
	if mErr != nil {
		return mErr.Error(), true
	}
	return string(b), false
}

func (s *Server) readMCPResource(ctx context.Context, uri string) (string, error) {
	var data any
	var err error
	switch uri {
	case "pharos://summary":
		data, err = s.mcpBuildClusterSummary(ctx)
	case "pharos://nodes":
		nodes, e := s.hub.BuildOverviews(ctx, true)
		data, err = map[string]any{"nodes": nodes, "count": len(nodes)}, e
	case "pharos://probes":
		probes, e := s.store.ListProbeTargets(ctx, false)
		data, err = map[string]any{"probes": probes, "count": len(probes)}, e
	default:
		return "", fmt.Errorf("resource not found: %s", uri)
	}
	if err != nil {
		return "", err
	}
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (s *Server) resolveNodeID(ctx context.Context, idOrName string) (string, error) {
	q := strings.TrimSpace(idOrName)
	if q == "" {
		return "", errors.New("node_id is required")
	}
	if _, err := s.store.GetNode(ctx, q, false); err == nil {
		return q, nil
	}
	nodes, err := s.store.ListNodes(ctx, false)
	if err != nil {
		return "", err
	}
	var matches []model.Node
	for _, n := range nodes {
		if strings.EqualFold(n.Name, q) {
			matches = append(matches, n)
		}
	}
	if len(matches) == 1 {
		return matches[0].ID, nil
	}
	if len(matches) > 1 {
		return "", fmt.Errorf("multiple nodes match name %q; please specify exact node_id", q)
	}
	return "", fmt.Errorf("node not found: %s", q)
}

func (s *Server) mcpBuildClusterSummary(ctx context.Context) (any, error) {
	cfg, err := s.store.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	nodes, err := s.hub.BuildOverviews(ctx, true)
	if err != nil {
		return nil, err
	}
	probes, _ := s.store.ListProbeTargets(ctx, false)

	type alertItem struct {
		Severity string `json:"severity"` // critical | warning
		Category string `json:"category"` // offline | traffic | expiry | resource | probe
		NodeID   string `json:"node_id"`
		NodeName string `json:"node_name"`
		Message  string `json:"message"`
	}

	var onlineCount int
	var cpuSum, memSum float64
	var metricCount int
	var netInTotal, netOutTotal uint64
	monthlyByCur := make(map[string]float64)
	alerts := make([]alertItem, 0)
	now := time.Now().Unix()
	from1h := now - 3600

	for _, n := range nodes {
		if n.Online {
			onlineCount++
		} else {
			alerts = append(alerts, alertItem{
				Severity: "critical",
				Category: "offline",
				NodeID:   n.ID,
				NodeName: n.Name,
				Message:  "Node is offline",
			})
		}
		if n.Latest != nil {
			if n.Online {
				cpuSum += n.Latest.CPUPercent
				memSum += n.Latest.MemPercent
				metricCount++
				netInTotal += n.Latest.NetInSpeed
				netOutTotal += n.Latest.NetOutSpeed
			}
			if n.Online && n.Latest.CPUPercent >= 85 {
				alerts = append(alerts, alertItem{
					Severity: "warning",
					Category: "resource",
					NodeID:   n.ID,
					NodeName: n.Name,
					Message:  fmt.Sprintf("High CPU usage: %.1f%%", n.Latest.CPUPercent),
				})
			}
			if n.Online && n.Latest.MemPercent >= 85 {
				alerts = append(alerts, alertItem{
					Severity: "warning",
					Category: "resource",
					NodeID:   n.ID,
					NodeName: n.Name,
					Message:  fmt.Sprintf("High memory usage: %.1f%%", n.Latest.MemPercent),
				})
			}
			if n.Latest.DiskPercent >= 90 {
				alerts = append(alerts, alertItem{
					Severity: "warning",
					Category: "resource",
					NodeID:   n.ID,
					NodeName: n.Name,
					Message:  fmt.Sprintf("High disk usage: %.1f%%", n.Latest.DiskPercent),
				})
			}
		}
		if n.Traffic.LimitBytes > 0 && n.Traffic.UsedPercent >= 80 {
			sev := "warning"
			if n.Traffic.UsedPercent >= 95 {
				sev = "critical"
			}
			alerts = append(alerts, alertItem{
				Severity: sev,
				Category: "traffic",
				NodeID:   n.ID,
				NodeName: n.Name,
				Message:  fmt.Sprintf("Monthly traffic at %.1f%%", n.Traffic.UsedPercent),
			})
		}
		if n.Billing.Price > 0 {
			if m := monthlyCostEquivalent(n.Billing.Price, n.Billing.Cycle); m > 0 {
				cur := strings.ToUpper(strings.TrimSpace(n.Billing.Currency))
				if cur == "" {
					cur = "CNY"
				}
				monthlyByCur[cur] = roundTwo(monthlyByCur[cur] + m)
			}
		}
		if n.Billing.ExpiresAt > 0 {
			days := int(math.Ceil(float64(n.Billing.ExpiresAt-now) / 86400))
			if days <= 0 {
				alerts = append(alerts, alertItem{
					Severity: "critical",
					Category: "expiry",
					NodeID:   n.ID,
					NodeName: n.Name,
					Message:  "VPS subscription has expired",
				})
			} else if days <= 14 {
				sev := "warning"
				if days <= 3 {
					sev = "critical"
				}
				alerts = append(alerts, alertItem{
					Severity: sev,
					Category: "expiry",
					NodeID:   n.ID,
					NodeName: n.Name,
					Message:  fmt.Sprintf("VPS expires in %d day(s)", days),
				})
			}
		}

		// Surface probe packet loss over the past 1h for online nodes.
		if n.Online && len(probes) > 0 {
			if series, err := s.store.QueryNodeProbes(ctx, n.ID, from1h, 1); err == nil {
				for _, ps := range series {
					if ps.LossPercent >= 5 {
						sev := "warning"
						if ps.LossPercent >= 25 {
							sev = "critical"
						}
						alerts = append(alerts, alertItem{
							Severity: sev,
							Category: "probe",
							NodeID:   n.ID,
							NodeName: n.Name,
							Message:  fmt.Sprintf("Probe %s (%s) packet loss %.1f%% (avg %.1fms)", ps.TargetName, ps.Target, ps.LossPercent, ps.AvgLatency),
						})
					}
				}
			}
		}
	}

	var avgCPU, avgMem float64
	if metricCount > 0 {
		avgCPU = roundTwo(cpuSum / float64(metricCount))
		avgMem = roundTwo(memSum / float64(metricCount))
	}
	annualByCur := make(map[string]float64, len(monthlyByCur))
	for k, v := range monthlyByCur {
		annualByCur[k] = roundTwo(v * 12)
	}

	return map[string]any{
		"site_name":               cfg.SiteName,
		"version":                 version.Version,
		"timestamp":               now,
		"total_nodes":             len(nodes),
		"online_nodes":            onlineCount,
		"offline_nodes":           len(nodes) - onlineCount,
		"avg_cpu_percent":         avgCPU,
		"avg_mem_percent":         avgMem,
		"total_net_in_bytes_sec":  netInTotal,
		"total_net_out_bytes_sec": netOutTotal,
		"probe_target_count":      len(probes),
		"billing_monthly_by_cur":  monthlyByCur,
		"billing_annual_by_cur":   annualByCur,
		"alert_count":             len(alerts),
		"alerts":                  alerts,
	}, nil
}

func monthlyCostEquivalent(price float64, cycle string) float64 {
	if price <= 0 {
		return 0
	}
	switch strings.ToLower(strings.TrimSpace(cycle)) {
	case "monthly":
		return price
	case "quarterly":
		return price / 3
	case "semiannual":
		return price / 6
	case "annual":
		return price / 12
	default:
		return 0
	}
}

func roundTwo(v float64) float64 {
	return math.Round(v*100) / 100
}

func (s *Server) mcpListNodes(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Group      string `json:"group"`
		Region     string `json:"region"`
		OnlineOnly bool   `json:"online_only"`
		Search     string `json:"search"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}

	nodes, err := s.hub.BuildOverviews(ctx, true)
	if err != nil {
		return nil, err
	}

	g := strings.ToLower(strings.TrimSpace(args.Group))
	reg := strings.ToUpper(strings.TrimSpace(args.Region))
	q := strings.ToLower(strings.TrimSpace(args.Search))

	filtered := make([]model.NodeOverview, 0, len(nodes))
	for _, n := range nodes {
		if args.OnlineOnly && !n.Online {
			continue
		}
		if g != "" && strings.ToLower(n.GroupName) != g {
			continue
		}
		if reg != "" && strings.ToUpper(n.Region) != reg {
			continue
		}
		if q != "" {
			hostname := ""
			if n.HostInfo != nil {
				hostname = n.HostInfo.Hostname
			}
			hay := strings.ToLower(n.ID + " " + n.Name + " " + n.GroupName + " " + n.Region + " " + n.Tags + " " + hostname + " " + n.Note)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		filtered = append(filtered, n)
	}

	return map[string]any{
		"count": len(filtered),
		"nodes": filtered,
	}, nil
}

func (s *Server) mcpGetNodeDetail(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		NodeID string `json:"node_id"`
		Name   string `json:"name"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	target := strings.TrimSpace(args.NodeID)
	if target == "" {
		target = strings.TrimSpace(args.Name)
	}
	id, err := s.resolveNodeID(ctx, target)
	if err != nil {
		return nil, err
	}
	ov, err := s.hub.BuildNodeOverview(ctx, id, true)
	if err != nil {
		return nil, err
	}

	type probeBrief struct {
		TargetID    string  `json:"target_id"`
		TargetName  string  `json:"target_name"`
		Type        string  `json:"type"`
		Target      string  `json:"target"`
		AvgLatency  float64 `json:"avg_latency_ms"`
		LossPercent float64 `json:"loss_percent"`
		SampleCount int     `json:"sample_count"`
	}
	probeBriefs := make([]probeBrief, 0)
	if series, err := s.store.QueryNodeProbes(ctx, id, time.Now().Add(-time.Hour).Unix(), 1); err == nil {
		for _, ps := range series {
			probeBriefs = append(probeBriefs, probeBrief{
				TargetID:    ps.TargetID,
				TargetName:  ps.TargetName,
				Type:        ps.Type,
				Target:      ps.Target,
				AvgLatency:  ps.AvgLatency,
				LossPercent: ps.LossPercent,
				SampleCount: len(ps.Points),
			})
		}
	}

	return map[string]any{
		"node":             ov,
		"recent_1h_probes": probeBriefs,
	}, nil
}

func (s *Server) mcpGetNodeMetrics(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		NodeID    string `json:"node_id"`
		Range     string `json:"range"`
		MaxPoints *int   `json:"max_points"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	id, err := s.resolveNodeID(ctx, args.NodeID)
	if err != nil {
		return nil, err
	}

	rng := args.Range
	var duration time.Duration
	var bucketSec int64
	switch rng {
	case "6h":
		duration = 6 * time.Hour
		bucketSec = 60
	case "24h":
		duration = 24 * time.Hour
		bucketSec = 240
	case "7d":
		duration = 7 * 24 * time.Hour
		bucketSec = 1800
	default:
		rng = "1h"
		duration = 1 * time.Hour
		bucketSec = 10
	}

	points, err := s.store.QueryMetrics(ctx, id, time.Now().Add(-duration).Unix(), bucketSec)
	if err != nil {
		return nil, err
	}

	var cpuSum, cpuMax, memSum, memMax, diskSum, tempMax float64
	var netInSum, netInMax, netOutSum, netOutMax, diskReadMax, diskWriteMax uint64
	for _, p := range points {
		cpuSum += p.CPUPercent
		if p.CPUPercent > cpuMax {
			cpuMax = p.CPUPercent
		}
		memSum += p.MemPercent
		if p.MemPercent > memMax {
			memMax = p.MemPercent
		}
		diskSum += p.DiskPercent
		if p.Temperature > tempMax {
			tempMax = p.Temperature
		}
		netInSum += p.NetInSpeed
		if p.NetInSpeed > netInMax {
			netInMax = p.NetInSpeed
		}
		netOutSum += p.NetOutSpeed
		if p.NetOutSpeed > netOutMax {
			netOutMax = p.NetOutSpeed
		}
		if p.DiskReadSpeed > diskReadMax {
			diskReadMax = p.DiskReadSpeed
		}
		if p.DiskWriteSpeed > diskWriteMax {
			diskWriteMax = p.DiskWriteSpeed
		}
	}

	summary := map[string]any{
		"total_points": len(points),
	}
	if n := float64(len(points)); n > 0 {
		summary["cpu_avg_percent"] = roundTwo(cpuSum / n)
		summary["cpu_max_percent"] = roundTwo(cpuMax)
		summary["mem_avg_percent"] = roundTwo(memSum / n)
		summary["mem_max_percent"] = roundTwo(memMax)
		summary["disk_avg_percent"] = roundTwo(diskSum / n)
		summary["temp_max_celsius"] = roundTwo(tempMax)
		summary["net_in_avg_bytes_sec"] = netInSum / uint64(len(points))
		summary["net_in_max_bytes_sec"] = netInMax
		summary["net_out_avg_bytes_sec"] = netOutSum / uint64(len(points))
		summary["net_out_max_bytes_sec"] = netOutMax
		summary["disk_read_max_bytes_sec"] = diskReadMax
		summary["disk_write_max_bytes_sec"] = diskWriteMax
	}

	maxPts := 60
	if args.MaxPoints != nil {
		maxPts = *args.MaxPoints
	}
	if maxPts < 0 {
		maxPts = 0
	}
	if maxPts > 300 {
		maxPts = 300
	}

	sampled := downsampleMetrics(points, maxPts)
	return map[string]any{
		"node_id": id,
		"range":   rng,
		"summary": summary,
		"points":  sampled,
	}, nil
}

func downsampleMetrics(points []model.MetricSnapshot, maxPts int) []model.MetricSnapshot {
	if maxPts == 0 || len(points) == 0 {
		return []model.MetricSnapshot{}
	}
	if len(points) <= maxPts {
		return points
	}
	out := make([]model.MetricSnapshot, 0, maxPts)
	step := float64(len(points)-1) / float64(maxPts-1)
	if maxPts == 1 {
		return []model.MetricSnapshot{points[len(points)-1]}
	}
	for i := 0; i < maxPts; i++ {
		idx := int(math.Round(float64(i) * step))
		if idx >= len(points) {
			idx = len(points) - 1
		}
		out = append(out, points[idx])
	}
	return out
}

func (s *Server) mcpGetNodeProbes(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		NodeID        string `json:"node_id"`
		Range         string `json:"range"`
		IncludePoints bool   `json:"include_points"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	id, err := s.resolveNodeID(ctx, args.NodeID)
	if err != nil {
		return nil, err
	}

	rng := args.Range
	var duration time.Duration
	var bucketSec int64
	switch rng {
	case "6h":
		duration = 6 * time.Hour
		bucketSec = 120
	case "24h":
		duration = 24 * time.Hour
		bucketSec = 300
	case "7d":
		duration = 7 * 24 * time.Hour
		bucketSec = 1800
	default:
		rng = "1h"
		duration = 1 * time.Hour
		bucketSec = 1
	}

	series, err := s.store.QueryNodeProbes(ctx, id, time.Now().Add(-duration).Unix(), bucketSec)
	if err != nil {
		return nil, err
	}

	type seriesOut struct {
		TargetID    string              `json:"target_id"`
		TargetName  string              `json:"target_name"`
		Type        string              `json:"type"`
		Target      string              `json:"target"`
		AvgLatency  float64             `json:"avg_latency_ms"`
		MinLatency  float64             `json:"min_latency_ms"`
		MaxLatency  float64             `json:"max_latency_ms"`
		LossPercent float64             `json:"loss_percent"`
		SampleCount int                 `json:"sample_count"`
		Points      []model.ProbeResult `json:"points,omitempty"`
	}

	out := make([]seriesOut, 0, len(series))
	for _, ps := range series {
		minL, maxL := -1.0, -1.0
		for _, pt := range ps.Points {
			if pt.Success && pt.LatencyMs >= 0 {
				if minL < 0 || pt.LatencyMs < minL {
					minL = pt.LatencyMs
				}
				if pt.LatencyMs > maxL {
					maxL = pt.LatencyMs
				}
			}
		}
		item := seriesOut{
			TargetID:    ps.TargetID,
			TargetName:  ps.TargetName,
			Type:        ps.Type,
			Target:      ps.Target,
			AvgLatency:  ps.AvgLatency,
			MinLatency:  roundTwo(math.Max(0, minL)),
			MaxLatency:  roundTwo(math.Max(0, maxL)),
			LossPercent: ps.LossPercent,
			SampleCount: len(ps.Points),
		}
		if args.IncludePoints {
			item.Points = ps.Points
		}
		out = append(out, item)
	}

	return map[string]any{
		"node_id": id,
		"range":   rng,
		"series":  out,
	}, nil
}

func (s *Server) mcpListProbes(ctx context.Context) (any, error) {
	probes, err := s.store.ListProbeTargets(ctx, false)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"count":  len(probes),
		"probes": probes,
	}, nil
}

func (s *Server) mcpGetSettings(ctx context.Context) (any, error) {
	cfg, err := s.store.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"site_name":             cfg.SiteName,
		"site_subtitle":         cfg.SiteSubtitle,
		"public_url":            cfg.PublicURL,
		"public_view":           cfg.PublicView,
		"default_view_mode":     cfg.DefaultViewMode,
		"offline_threshold_sec": cfg.OfflineThresholdSec,
		"retention_days":        cfg.RetentionDays,
		"mcp_enabled":           cfg.MCPEnabled,
		"version":               version.Version,
	}, nil
}

func parseExpiresAtInput(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "0" {
		return 0, nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		if n < 0 {
			return 0, nil
		}
		return n, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.Unix(), nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UTC().Unix(), nil
	}
	return 0, fmt.Errorf("invalid expires_at %q (expected YYYY-MM-DD, RFC3339, or Unix seconds)", raw)
}

func isSafeShellWord(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		isSafePunct := c == '.' || c == '_' || c == ':' || c == '/' || c == '-'
		if !isAlpha && !isDigit && !isSafePunct {
			return false
		}
	}
	return true
}

func shellQuoteArg(s string) string {
	if isSafeShellWord(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func buildDeploySnippets(baseURL string, node model.Node) map[string]string {
	cleanURL := "http://127.0.0.1:28080"
	if norm, err := store.NormalizePublicURL(strings.TrimSpace(baseURL)); err == nil && norm != "" {
		cleanURL = norm
	}

	tls := strings.HasPrefix(cleanURL, "https://")
	host := "127.0.0.1"
	port := 80
	if tls {
		port = 443
	}
	if u, err := url.Parse(cleanURL); err == nil && u.Host != "" {
		host = u.Hostname()
		if pStr := u.Port(); pStr != "" {
			if p, err := strconv.Atoi(pStr); err == nil && p > 0 {
				port = p
			}
		}
	}

	tlsFlag := ""
	if tls {
		tlsFlag = " --tls"
	}
	scriptURL := cleanURL + "/install-agent.sh"
	installCmd := fmt.Sprintf("curl -fsSL %s | sudo bash -s -- --host %s --port %d%s --id %s --token %s",
		shellQuoteArg(scriptURL), shellQuoteArg(host), port, tlsFlag, shellQuoteArg(node.ID), shellQuoteArg(node.Token))
	manualCmd := fmt.Sprintf("./pharos-agent --host %s --port %d%s --id %s --token %s",
		shellQuoteArg(host), port, tlsFlag, shellQuoteArg(node.ID), shellQuoteArg(node.Token))

	configYML := fmt.Sprintf(`server:
  host: %q
  port: %d
  tls: %t
agent:
  id: %q
  token: %q
  auto_update: false
report:
  interval_sec: 2
`, host, port, tls, node.ID, node.Token)

	return map[string]string{
		"server_url":       cleanURL,
		"install_command":  installCmd,
		"manual_command":   manualCmd,
		"agent_config_yml": configYML,
	}
}

func (s *Server) mcpCreateNode(ctx context.Context, rawArgs json.RawMessage, baseURL string) (any, error) {
	var args struct {
		Name              string   `json:"name"`
		GroupName         string   `json:"group_name"`
		Region            string   `json:"region"`
		Tags              string   `json:"tags"`
		Note              string   `json:"note"`
		HideForGuest      bool     `json:"hide_for_guest"`
		BandwidthInMbps   int      `json:"bandwidth_in_mbps"`
		BandwidthOutMbps  int      `json:"bandwidth_out_mbps"`
		SortOrder         int      `json:"sort_order"`
		TrafficLimitGB         *float64 `json:"traffic_limit_gb"`
		TrafficLimitBytes      *uint64  `json:"traffic_limit_bytes"`
		TrafficMode            string   `json:"traffic_mode"`
		TrafficResetDay        *int     `json:"traffic_reset_day"`
		TrafficMonthlyAddGB    *float64 `json:"traffic_monthly_add_gb"`
		TrafficMonthlyAddBytes *uint64  `json:"traffic_monthly_add_bytes"`
		BillingPrice      float64  `json:"billing_price"`
		BillingCurrency   string   `json:"billing_currency"`
		BillingCycle      string   `json:"billing_cycle"`
		BillingAutoRenew  bool     `json:"billing_auto_renew"`
		ExpiresAt         string   `json:"expires_at"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}

	var limitBytes uint64
	if args.TrafficLimitBytes != nil {
		limitBytes = *args.TrafficLimitBytes
	} else if args.TrafficLimitGB != nil && *args.TrafficLimitGB > 0 {
		limitBytes = uint64(*args.TrafficLimitGB * 1024 * 1024 * 1024)
	}

	expUnix, err := parseExpiresAtInput(args.ExpiresAt)
	if err != nil {
		return nil, err
	}

	resetDay := 1
	if args.TrafficResetDay != nil {
		resetDay = *args.TrafficResetDay
	}

	var monthlyAddBytes uint64
	if args.TrafficMonthlyAddBytes != nil {
		monthlyAddBytes = *args.TrafficMonthlyAddBytes
	} else if args.TrafficMonthlyAddGB != nil && *args.TrafficMonthlyAddGB > 0 {
		monthlyAddBytes = uint64(*args.TrafficMonthlyAddGB * 1024 * 1024 * 1024)
	}

	node, err := s.store.CreateNode(ctx, store.NodeUpsertInput{
		Name:             args.Name,
		GroupName:        args.GroupName,
		Region:           args.Region,
		Tags:             args.Tags,
		Note:             args.Note,
		HideForGuest:     args.HideForGuest,
		BandwidthInMbps:  args.BandwidthInMbps,
		BandwidthOutMbps: args.BandwidthOutMbps,
		SortOrder:        args.SortOrder,
		Traffic: model.TrafficConfig{
			LimitBytes:      limitBytes,
			Mode:            args.TrafficMode,
			ResetDay:        resetDay,
			MonthlyAddBytes: monthlyAddBytes,
		},
		Billing: model.BillingInfo{
			Price:     args.BillingPrice,
			Currency:  args.BillingCurrency,
			Cycle:     args.BillingCycle,
			ExpiresAt: expUnix,
			AutoRenew: args.BillingAutoRenew,
		},
	})
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"node":   node,
		"deploy": buildDeploySnippets(baseURL, node),
	}, nil
}

func (s *Server) mcpUpdateNode(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		NodeID             string   `json:"node_id"`
		Name               *string  `json:"name"`
		GroupName          *string  `json:"group_name"`
		Region             *string  `json:"region"`
		Tags               *string  `json:"tags"`
		Note               *string  `json:"note"`
		HideForGuest       *bool    `json:"hide_for_guest"`
		BandwidthInMbps    *int     `json:"bandwidth_in_mbps"`
		BandwidthOutMbps   *int     `json:"bandwidth_out_mbps"`
		SortOrder          *int     `json:"sort_order"`
		TrafficLimitGB         *float64 `json:"traffic_limit_gb"`
		TrafficLimitBytes      *uint64  `json:"traffic_limit_bytes"`
		TrafficMode            *string  `json:"traffic_mode"`
		TrafficResetDay        *int     `json:"traffic_reset_day"`
		TrafficMonthlyAddGB    *float64 `json:"traffic_monthly_add_gb"`
		TrafficMonthlyAddBytes *uint64  `json:"traffic_monthly_add_bytes"`
		CalibrateUsedGB    *float64 `json:"calibrate_used_gb"`
		CalibrateUsedBytes *uint64  `json:"calibrate_used_bytes"`
		ResetCycleUsage    bool     `json:"reset_cycle_usage"`
		BillingPrice       *float64 `json:"billing_price"`
		BillingCurrency    *string  `json:"billing_currency"`
		BillingCycle       *string  `json:"billing_cycle"`
		BillingAutoRenew   *bool    `json:"billing_auto_renew"`
		ExpiresAt          *string  `json:"expires_at"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}

	id, err := s.resolveNodeID(ctx, args.NodeID)
	if err != nil {
		return nil, err
	}
	existing, err := s.store.GetNode(ctx, id, false)
	if err != nil {
		return nil, err
	}

	in := store.NodeUpsertInput{
		Name:         existing.Name,
		GroupName:    existing.GroupName,
		Region:       existing.Region,
		Tags:         existing.Tags,
		Note:         existing.Note,
		HideForGuest:     existing.HideForGuest,
		BandwidthInMbps:  existing.BandwidthInMbps,
		BandwidthOutMbps: existing.BandwidthOutMbps,
		SortOrder:        existing.SortOrder,
		Traffic: model.TrafficConfig{
			LimitBytes:      existing.Traffic.LimitBytes,
			Mode:            existing.Traffic.Mode,
			ResetDay:        existing.Traffic.ResetDay,
			MonthlyAddBytes: existing.Traffic.MonthlyAddBytes,
		},
		Billing:         existing.Billing,
		ResetCycleUsage: args.ResetCycleUsage,
	}

	if args.Name != nil {
		in.Name = *args.Name
	}
	if args.GroupName != nil {
		in.GroupName = *args.GroupName
	}
	if args.Region != nil {
		in.Region = *args.Region
	}
	if args.Tags != nil {
		in.Tags = *args.Tags
	}
	if args.Note != nil {
		in.Note = *args.Note
	}
	if args.HideForGuest != nil {
		in.HideForGuest = *args.HideForGuest
	}
	if args.BandwidthInMbps != nil {
		in.BandwidthInMbps = *args.BandwidthInMbps
	}
	if args.BandwidthOutMbps != nil {
		in.BandwidthOutMbps = *args.BandwidthOutMbps
	}
	if args.SortOrder != nil {
		in.SortOrder = *args.SortOrder
	}
	if args.TrafficLimitBytes != nil {
		in.Traffic.LimitBytes = *args.TrafficLimitBytes
	} else if args.TrafficLimitGB != nil {
		if *args.TrafficLimitGB <= 0 {
			in.Traffic.LimitBytes = 0
		} else {
			in.Traffic.LimitBytes = uint64(*args.TrafficLimitGB * 1024 * 1024 * 1024)
		}
	}
	if args.TrafficMode != nil {
		in.Traffic.Mode = *args.TrafficMode
	}
	if args.TrafficResetDay != nil {
		in.Traffic.ResetDay = *args.TrafficResetDay
	}
	if args.TrafficMonthlyAddBytes != nil {
		in.Traffic.MonthlyAddBytes = *args.TrafficMonthlyAddBytes
	} else if args.TrafficMonthlyAddGB != nil {
		if *args.TrafficMonthlyAddGB <= 0 {
			in.Traffic.MonthlyAddBytes = 0
		} else {
			in.Traffic.MonthlyAddBytes = uint64(*args.TrafficMonthlyAddGB * 1024 * 1024 * 1024)
		}
	}
	if args.CalibrateUsedBytes != nil {
		in.CalibrateUsedBytes = args.CalibrateUsedBytes
	} else if args.CalibrateUsedGB != nil && *args.CalibrateUsedGB >= 0 {
		v := uint64(*args.CalibrateUsedGB * 1024 * 1024 * 1024)
		in.CalibrateUsedBytes = &v
	}
	if args.BillingPrice != nil {
		in.Billing.Price = *args.BillingPrice
	}
	if args.BillingCurrency != nil {
		in.Billing.Currency = *args.BillingCurrency
	}
	if args.BillingCycle != nil {
		in.Billing.Cycle = *args.BillingCycle
	}
	if args.BillingAutoRenew != nil {
		in.Billing.AutoRenew = *args.BillingAutoRenew
	}
	if args.ExpiresAt != nil {
		expUnix, err := parseExpiresAtInput(*args.ExpiresAt)
		if err != nil {
			return nil, err
		}
		in.Billing.ExpiresAt = expUnix
	}

	updated, err := s.store.UpdateNode(ctx, id, in)
	if err != nil {
		return nil, err
	}
	s.hub.ReloadTraffic(ctx, id)
	return updated, nil
}

func (s *Server) mcpDeleteNode(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		NodeID  string `json:"node_id"`
		Confirm bool   `json:"confirm"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	if !args.Confirm {
		return nil, errors.New("refused: confirm must be true to permanently delete a node")
	}
	id := strings.TrimSpace(args.NodeID)
	if id == "" {
		return nil, errors.New("node_id is required")
	}
	if err := s.store.DeleteNode(ctx, id); err != nil {
		return nil, err
	}
	s.hub.DisconnectNode(id)
	return map[string]any{"deleted": true, "node_id": id}, nil
}

func (s *Server) mcpGetNodeDeployCommand(ctx context.Context, rawArgs json.RawMessage, baseURL string) (any, error) {
	var args struct {
		NodeID    string `json:"node_id"`
		ServerURL string `json:"server_url"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	id, err := s.resolveNodeID(ctx, args.NodeID)
	if err != nil {
		return nil, err
	}
	node, err := s.store.GetNode(ctx, id, true)
	if err != nil {
		return nil, err
	}
	targetURL := strings.TrimSpace(args.ServerURL)
	if targetURL != "" {
		norm, err := store.NormalizePublicURL(targetURL)
		if err != nil {
			return nil, fmt.Errorf("invalid server_url: %w", err)
		}
		targetURL = norm
	} else {
		targetURL = baseURL
	}
	return map[string]any{
		"node_id":   node.ID,
		"node_name": node.Name,
		"deploy":    buildDeploySnippets(targetURL, node),
	}, nil
}

func (s *Server) mcpTriggerNodeUpdate(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		NodeID string `json:"node_id"`
		Force  bool   `json:"force"`
		Source string `json:"source"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, fmt.Errorf("invalid arguments: %w", err)
		}
	}
	source, err := parseOptionalUpdateSource(args.Source)
	if err != nil {
		return nil, err
	}
	target := strings.TrimSpace(args.NodeID)
	if target == "" || strings.EqualFold(target, "all") {
		sent, skipped := s.hub.TriggerUpdateAll(!args.Force, version.AgentVersion, source)
		return map[string]any{
			"ok":             true,
			"sent_count":     len(sent),
			"node_ids":       sent,
			"skipped_count":  skipped,
			"source":         source,
			"target_version": version.AgentVersion,
		}, nil
	}
	id, err := s.resolveNodeID(ctx, target)
	if err != nil {
		return nil, err
	}
	if !s.hub.TriggerNodeUpdate(id, source) {
		return nil, errors.New("node is offline")
	}
	return map[string]any{
		"ok":             true,
		"node_id":        id,
		"source":         source,
		"target_version": version.AgentVersion,
	}, nil
}

func (s *Server) mcpRotateNodeToken(ctx context.Context, rawArgs json.RawMessage, baseURL string) (any, error) {
	var args struct {
		NodeID  string `json:"node_id"`
		Confirm bool   `json:"confirm"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	if !args.Confirm {
		return nil, errors.New("refused: confirm must be true to rotate a node token")
	}
	id := strings.TrimSpace(args.NodeID)
	if id == "" {
		return nil, errors.New("node_id is required")
	}
	token, err := s.store.RotateNodeToken(ctx, id)
	if err != nil {
		return nil, err
	}
	s.hub.DisconnectNode(id)
	node, err := s.store.GetNode(ctx, id, true)
	if err != nil {
		return map[string]any{"node_id": id, "token": token}, nil
	}
	return map[string]any{
		"node_id": id,
		"token":   token,
		"deploy":  buildDeploySnippets(baseURL, node),
	}, nil
}

func (s *Server) mcpCreateProbe(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Name         string   `json:"name"`
		Type         string   `json:"type"`
		Target       string   `json:"target"`
		IntervalSec  int      `json:"interval_sec"`
		Enabled      *bool    `json:"enabled"`
		AllNodes     *bool    `json:"all_nodes"`
		NodeIDs      []string `json:"node_ids"`
		ExpectStatus int      `json:"expect_status"`
		Keyword      string   `json:"keyword"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	enabled := true
	if args.Enabled != nil {
		enabled = *args.Enabled
	}
	allNodes := true
	if args.AllNodes != nil {
		allNodes = *args.AllNodes
	} else if len(args.NodeIDs) > 0 {
		allNodes = false
	}
	if args.IntervalSec <= 0 {
		args.IntervalSec = 60
	}
	p, err := s.store.CreateProbeTargetScoped(ctx, args.Name, args.Type, args.Target, args.IntervalSec, enabled, args.ExpectStatus, args.Keyword, allNodes, args.NodeIDs)
	if err != nil {
		return nil, err
	}
	s.hub.BroadcastProbes(ctx)
	return p, nil
}

func (s *Server) mcpUpdateProbe(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		ProbeID      string    `json:"probe_id"`
		Name         *string   `json:"name"`
		Type         *string   `json:"type"`
		Target       *string   `json:"target"`
		IntervalSec  *int      `json:"interval_sec"`
		Enabled      *bool     `json:"enabled"`
		AllNodes     *bool     `json:"all_nodes"`
		NodeIDs      *[]string `json:"node_ids"`
		ExpectStatus *int      `json:"expect_status"`
		Keyword      *string   `json:"keyword"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	id := strings.TrimSpace(args.ProbeID)
	if id == "" {
		return nil, errors.New("probe_id is required")
	}
	probes, err := s.store.ListProbeTargets(ctx, false)
	if err != nil {
		return nil, err
	}
	var existing *model.ProbeTarget
	for _, p := range probes {
		if p.ID == id {
			cp := p
			existing = &cp
			break
		}
	}
	if existing == nil {
		return nil, fmt.Errorf("probe not found: %s", id)
	}

	name := existing.Name
	typ := existing.Type
	target := existing.Target
	interval := existing.IntervalSec
	enabled := existing.Enabled
	allNodes := existing.AllNodes
	nodeIDs := existing.NodeIDs
	expectStatus := existing.ExpectStatus
	keyword := existing.Keyword
	if args.Name != nil {
		name = *args.Name
	}
	if args.Type != nil {
		typ = *args.Type
	}
	if args.Target != nil {
		target = *args.Target
	}
	if args.IntervalSec != nil {
		interval = *args.IntervalSec
	}
	if args.Enabled != nil {
		enabled = *args.Enabled
	}
	if args.AllNodes != nil {
		allNodes = *args.AllNodes
		if allNodes {
			nodeIDs = nil
		}
	}
	if args.NodeIDs != nil {
		nodeIDs = *args.NodeIDs
		if args.AllNodes == nil {
			allNodes = false
		}
	}
	if args.ExpectStatus != nil {
		expectStatus = *args.ExpectStatus
	}
	if args.Keyword != nil {
		keyword = *args.Keyword
	}

	updated, err := s.store.UpdateProbeTargetScoped(ctx, id, name, typ, target, interval, enabled, expectStatus, keyword, allNodes, nodeIDs)
	if err != nil {
		return nil, err
	}
	s.hub.BroadcastProbes(ctx)
	return updated, nil
}

func (s *Server) mcpDeleteProbe(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		ProbeID string `json:"probe_id"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	id := strings.TrimSpace(args.ProbeID)
	if id == "" {
		return nil, errors.New("probe_id is required")
	}
	if err := s.store.DeleteProbeTarget(ctx, id); err != nil {
		return nil, err
	}
	s.hub.BroadcastProbes(ctx)
	return map[string]any{"deleted": true, "probe_id": id}, nil
}

func (s *Server) mcpUpdateSettings(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		SiteName            *string `json:"site_name"`
		SiteSubtitle        *string `json:"site_subtitle"`
		PublicURL           *string `json:"public_url"`
		PublicView          *bool   `json:"public_view"`
		DefaultViewMode     *string `json:"default_view_mode"`
		OfflineThresholdSec *int    `json:"offline_threshold_sec"`
		RetentionDays       *int    `json:"retention_days"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	cfg, err := s.store.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	if args.SiteName != nil {
		cfg.SiteName = *args.SiteName
	}
	if args.SiteSubtitle != nil {
		cfg.SiteSubtitle = *args.SiteSubtitle
	}
	if args.PublicURL != nil {
		cfg.PublicURL = *args.PublicURL
	}
	if args.PublicView != nil {
		cfg.PublicView = *args.PublicView
	}
	if args.DefaultViewMode != nil {
		cfg.DefaultViewMode = *args.DefaultViewMode
	}
	if args.OfflineThresholdSec != nil {
		cfg.OfflineThresholdSec = *args.OfflineThresholdSec
	}
	if args.RetentionDays != nil {
		if err := validateRetentionDays(*args.RetentionDays); err != nil {
			return nil, err
		}
		cfg.RetentionDays = *args.RetentionDays
	}
	if err := s.store.UpdateSettings(ctx, cfg); err != nil {
		return nil, err
	}
	updated, err := s.store.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	s.hub.SetOfflineThreshold(updated.OfflineThresholdSec)
	return updated.SanitizedCopy(), nil
}

func (s *Server) mcpListAlerts(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Status string `json:"status"`
		Limit  int    `json:"limit"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	if args.Limit <= 0 {
		args.Limit = 50
	}
	active, err := s.store.ListActiveAlerts(ctx)
	if err != nil {
		return nil, err
	}
	history, err := s.store.ListAlerts(ctx, args.Limit)
	if err != nil {
		return nil, err
	}
	status := strings.ToLower(strings.TrimSpace(args.Status))
	if status == store.AlertStatusFiring || status == store.AlertStatusResolved {
		filtered := make([]model.AlertEvent, 0, len(history))
		for _, a := range history {
			if a.Status == status {
				filtered = append(filtered, a)
			}
		}
		history = filtered
	}
	return map[string]any{
		"active_count": len(active),
		"active":       active,
		"history":      history,
	}, nil
}

func (s *Server) mcpListIncidents(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		IncludeInactive *bool `json:"include_inactive"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	includeInactive := true
	if args.IncludeInactive != nil {
		includeInactive = *args.IncludeInactive
	}
	now := time.Now().Unix()
	list, err := s.store.ListIncidents(ctx, includeInactive, now)
	if err != nil {
		return nil, err
	}
	maint, _ := s.store.ActiveMaintenanceAt(ctx, now)
	return map[string]any{
		"under_maintenance": maint,
		"count":             len(list),
		"incidents":         list,
	}, nil
}

func (s *Server) mcpCreateIncident(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Title    string `json:"title"`
		Message  string `json:"message"`
		Kind     string `json:"kind"`
		Level    string `json:"level"`
		StartsAt int64  `json:"starts_at"`
		EndsAt   int64  `json:"ends_at"`
		Active   *bool  `json:"active"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	active := true
	if args.Active != nil {
		active = *args.Active
	}
	return s.store.CreateIncident(ctx, model.Incident{
		Title:    args.Title,
		Message:  args.Message,
		Kind:     args.Kind,
		Level:    args.Level,
		StartsAt: args.StartsAt,
		EndsAt:   args.EndsAt,
		Active:   active,
	})
}

func (s *Server) mcpUpdateIncident(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		IncidentID string  `json:"incident_id"`
		Title      *string `json:"title"`
		Message    *string `json:"message"`
		Kind       *string `json:"kind"`
		Level      *string `json:"level"`
		StartsAt   *int64  `json:"starts_at"`
		EndsAt     *int64  `json:"ends_at"`
		Active     *bool   `json:"active"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	id := strings.TrimSpace(args.IncidentID)
	if id == "" {
		return nil, errors.New("incident_id is required")
	}
	cur, err := s.store.GetIncident(ctx, id)
	if err != nil {
		return nil, err
	}
	if args.Title != nil {
		cur.Title = *args.Title
	}
	if args.Message != nil {
		cur.Message = *args.Message
	}
	if args.Kind != nil {
		cur.Kind = *args.Kind
	}
	if args.Level != nil {
		cur.Level = *args.Level
	}
	if args.StartsAt != nil {
		cur.StartsAt = *args.StartsAt
	}
	if args.EndsAt != nil {
		cur.EndsAt = *args.EndsAt
	}
	if args.Active != nil {
		cur.Active = *args.Active
	}
	return s.store.UpdateIncident(ctx, cur)
}

func (s *Server) mcpDeleteIncident(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		IncidentID string `json:"incident_id"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	id := strings.TrimSpace(args.IncidentID)
	if id == "" {
		return nil, errors.New("incident_id is required")
	}
	if err := s.store.DeleteIncident(ctx, id); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": true, "incident_id": id}, nil
}
