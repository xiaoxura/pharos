package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/xiaoxura/pharos/internal/model"
)

// A probes list larger than coder/websocket's 32 KiB default must still be
// readable; otherwise every agent reconnect-loops once ~150 probes exist.
func TestDialServerAcceptsLargeProbeList(t *testing.T) {
	probes := make([]model.ProbeTarget, 400)
	for i := range probes {
		probes[i] = model.ProbeTarget{
			ID:     fmt.Sprintf("probe-%04d-%s", i, strings.Repeat("x", 40)),
			Name:   fmt.Sprintf("Probe number %d with a reasonably long name", i),
			Target: fmt.Sprintf("https://service-%d.example.com/health/check", i),
		}
	}
	payload, err := json.Marshal(model.ServerMessage{Type: "probes", Probes: probes})
	if err != nil {
		t.Fatal(err)
	}
	if len(payload) <= 32<<10 {
		t.Fatalf("test payload too small to exercise the limit: %d bytes", len(payload))
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		_ = c.Write(r.Context(), websocket.MessageText, payload)
		// Keep the connection open until the client is done reading.
		_, _, _ = c.Read(r.Context())
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := dialServer(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), http.Header{})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.CloseNow()

	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read %d-byte probes message: %v", len(payload), err)
	}
	var msg model.ServerMessage
	if err := json.Unmarshal(data, &msg); err != nil || len(msg.Probes) != len(probes) {
		t.Fatalf("got %d probes, err=%v", len(msg.Probes), err)
	}
}

func TestNormalizeUpdateSourceAndMirror(t *testing.T) {
	for _, tc := range []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", "auto", false},
		{"auto", "auto", false},
		{"GITHUB", "github", false},
		{"controller", "controller", false},
		{"ftp", "", true},
	} {
		got, err := NormalizeUpdateSource(tc.in)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Fatalf("NormalizeUpdateSource(%q) = (%q, %v), want (%q, err=%v)", tc.in, got, err, tc.want, tc.wantErr)
		}
	}

	for _, tc := range []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", "", false},
		{"https://gh-proxy.org", "https://gh-proxy.org/", false},
		{"https://gh-proxy.org/", "https://gh-proxy.org/", false},
		{"http://gh-proxy.org/", "", true},
		{"https://127.0.0.1/", "", true},
		{"https://localhost/", "", true},
		{"https://user:pass@gh-proxy.org/", "", true},
	} {
		got, err := NormalizeUpdateMirror(tc.in)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Fatalf("NormalizeUpdateMirror(%q) = (%q, %v), want (%q, err=%v)", tc.in, got, err, tc.want, tc.wantErr)
		}
	}
}
