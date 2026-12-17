package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/xiaoxura/pharos/internal/model"
	"github.com/xiaoxura/pharos/internal/store"
)

type hubFixture struct {
	hub    *Hub
	nodeID string
	wsURL  string
}

func newHubFixture(t *testing.T) *hubFixture {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "pharos.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	node, err := st.CreateNode(context.Background(), store.NodeUpsertInput{Name: "n1"})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	hub := NewHub(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		hub.HandleAgent(r.Context(), node.ID, conn, "")
	}))
	t.Cleanup(srv.Close)
	return &hubFixture{hub: hub, nodeID: node.ID, wsURL: "ws" + strings.TrimPrefix(srv.URL, "http")}
}

// dial connects a fake agent that never reads, so it never answers close
// frames: the server-side Close handshake then blocks for its full timeout.
func (f *hubFixture) dial(t *testing.T) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, f.wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

func (f *hubFixture) current() *liveAgent {
	f.hub.mu.RLock()
	defer f.hub.mu.RUnlock()
	return f.hub.agents[f.nodeID]
}

func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) time.Duration {
	t.Helper()
	start := time.Now()
	for time.Since(start) < timeout {
		if cond() {
			return time.Since(start)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out after %s waiting for %s", timeout, what)
	return 0
}

// Regression: the hub used to call conn.Close (up to ~10s against an
// unresponsive peer) while holding h.mu, freezing every dashboard request and
// all agent ingestion during a reconnect or token rotation.
func TestHubDoesNotCloseUnderLock(t *testing.T) {
	f := newHubFixture(t)

	f.dial(t)
	waitFor(t, 2*time.Second, "first agent to register", func() bool { return f.current() != nil })
	first := f.current()

	// A reconnect replaces the old, unresponsive connection.
	f.dial(t)
	took := waitFor(t, 2*time.Second, "replacement to register", func() bool {
		cur := f.current()
		return cur != nil && cur != first
	})
	if took > time.Second {
		t.Fatalf("replacing a connection took %s; close handshake is blocking the hub", took)
	}

	// The lock must stay available while the old connection is still closing.
	done := make(chan struct{})
	go func() {
		_ = f.hub.IsOnline(f.nodeID)
		_, _ = f.hub.BuildOverviews(context.Background(), true)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("hub lock held while closing the replaced connection")
	}

	// Token rotation / node deletion must not block either.
	start := time.Now()
	f.hub.DisconnectNode(f.nodeID)
	if d := time.Since(start); d > time.Second {
		t.Fatalf("DisconnectNode took %s", d)
	}
	if f.current() != nil || f.hub.IsOnline(f.nodeID) {
		t.Fatal("node still registered after DisconnectNode")
	}
}

// A connection that is no longer the registered one (replaced, disconnected
// or reset) must stop updating live state.
func TestHubIgnoresStaleConnection(t *testing.T) {
	f := newHubFixture(t)
	c := f.dial(t)
	waitFor(t, 2*time.Second, "agent to register", func() bool { return f.current() != nil })

	f.hub.DisconnectNode(f.nodeID)

	msg, _ := json.Marshal(model.AgentMessage{Type: "metrics", Metrics: &model.MetricSnapshot{Timestamp: time.Now().Unix(), CPUPercent: 42}})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = c.Write(ctx, websocket.MessageText, msg) // may fail if the server already closed; both are fine
	time.Sleep(100 * time.Millisecond)

	f.hub.mu.RLock()
	_, cached := f.hub.latest[f.nodeID]
	_, registered := f.hub.agents[f.nodeID]
	f.hub.mu.RUnlock()
	if cached || registered {
		t.Fatalf("stale connection updated hub state (latest=%v agents=%v)", cached, registered)
	}
}

// Run with -race: BuildNodeOverview used to read liveAgent fields after RUnlock
// while HandleAgent wrote them under the lock.
func TestBuildNodeOverviewConcurrentWithMetrics(t *testing.T) {
	f := newHubFixture(t)
	c := f.dial(t)
	waitFor(t, 2*time.Second, "agent to register", func() bool { return f.current() != nil })

	// Drive the loop by a deadline, not by the write context: coder/websocket
	// closes the connection when a Write's context is cancelled mid-write, which
	// would take the agent offline right before the final assertion.
	deadline := time.Now().Add(400 * time.Millisecond)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for ctx.Err() == nil {
			_, _ = f.hub.BuildNodeOverview(context.Background(), f.nodeID, true)
		}
	}()

	// Metrics only: after the first sample is persisted, the handler no longer
	// touches SQLite, so no DB-pool mutex hides the race from the detector.
	for i := 0; time.Now().Before(deadline); i++ {
		m := model.AgentMessage{Type: "metrics", Metrics: &model.MetricSnapshot{Timestamp: time.Now().Unix(), CPUPercent: float64(i % 100)}}
		b, _ := json.Marshal(m)
		wctx, wcancel := context.WithTimeout(context.Background(), 2*time.Second)
		err := c.Write(wctx, websocket.MessageText, b)
		wcancel()
		if err != nil {
			t.Fatalf("write metrics: %v", err)
		}
	}
	wg.Wait()

	ov, err := f.hub.BuildNodeOverview(context.Background(), f.nodeID, true)
	if err != nil {
		t.Fatal(err)
	}
	if !ov.Online || ov.Latest == nil {
		t.Fatalf("expected live overview, got online=%v latest=%v", ov.Online, ov.Latest != nil)
	}
}
