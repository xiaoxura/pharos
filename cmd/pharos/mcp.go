package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// runMCPBridge exposes a newline-delimited JSON-RPC 2.0 MCP stdio server by
// forwarding each message to a Pharos controller's Streamable HTTP /mcp endpoint.
// This lets stdio-only MCP clients connect without requiring Node.js or mcp-remote.
func runMCPBridge(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	serverURL := fs.String("url", os.Getenv("PHAROS_URL"), "Pharos controller base URL or /mcp endpoint (or PHAROS_URL env)")
	token := fs.String("token", os.Getenv("PHAROS_MCP_TOKEN"), "Pharos MCP API token (or PHAROS_MCP_TOKEN env)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	endpoint := strings.TrimSpace(*serverURL)
	if endpoint == "" {
		endpoint = "http://127.0.0.1:28080/mcp"
	} else {
		endpoint = strings.TrimRight(endpoint, "/")
		if !strings.HasSuffix(endpoint, "/mcp") {
			endpoint += "/mcp"
		}
	}
	tok := strings.TrimSpace(*token)
	if tok == "" {
		return errors.New("MCP token is required (pass --token or set PHAROS_MCP_TOKEN)")
	}

	client := &http.Client{Timeout: 30 * time.Second}
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	writer := bufio.NewWriter(os.Stdout)

	var sessionID string
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(line))
		if err != nil {
			writeStdioBridgeError(writer, line, fmt.Sprintf("build request: %v", err))
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Authorization", "Bearer "+tok)
		if sessionID != "" {
			req.Header.Set("Mcp-Session-Id", sessionID)
		}

		resp, err := client.Do(req)
		if err != nil {
			writeStdioBridgeError(writer, line, fmt.Sprintf("request %s failed: %v", endpoint, err))
			continue
		}
		if sid := strings.TrimSpace(resp.Header.Get("Mcp-Session-Id")); sid != "" {
			sessionID = sid
		}
		respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		resp.Body.Close()

		if readErr != nil {
			writeStdioBridgeError(writer, line, fmt.Sprintf("read response: %v", readErr))
			continue
		}
		if resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusNoContent || len(bytes.TrimSpace(respBody)) == 0 {
			continue
		}
		if resp.StatusCode >= 400 {
			msg := strings.TrimSpace(string(respBody))
			if msg == "" {
				msg = resp.Status
			}
			writeStdioBridgeError(writer, line, fmt.Sprintf("HTTP %d: %s", resp.StatusCode, msg))
			continue
		}

		// Ensure newline-delimited single-line JSON on stdout.
		var compacted bytes.Buffer
		if err := json.Compact(&compacted, respBody); err == nil {
			_, _ = writer.Write(compacted.Bytes())
		} else {
			_, _ = writer.Write(bytes.TrimSpace(respBody))
		}
		_ = writer.WriteByte('\n')
		_ = writer.Flush()
	}
	return scanner.Err()
}

func writeStdioBridgeError(w *bufio.Writer, rawReq []byte, msg string) {
	var parsed struct {
		ID json.RawMessage `json:"id"`
	}
	_ = json.Unmarshal(rawReq, &parsed)
	idStr := strings.TrimSpace(string(parsed.ID))
	if idStr == "" || idStr == "null" {
		// Notification errors should not produce a stdout response.
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      parsed.ID,
		"error": map[string]any{
			"code":    -32000,
			"message": msg,
		},
	})
	_, _ = w.Write(payload)
	_ = w.WriteByte('\n')
	_ = w.Flush()
}
