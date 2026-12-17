package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
	"github.com/xiaoxura/pharos/internal/store"
)

type alertRetryFixture struct {
	srv    *Server
	st     *store.Store
	nodeID string
	hits   atomic.Int32
	fail   atomic.Bool
}

func newAlertRetryFixture(t *testing.T) *alertRetryFixture {
	t.Helper()
	f := &alertRetryFixture{}
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		if f.fail.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(hook.Close)

	st, err := store.Open(filepath.Join(t.TempDir(), "pharos.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	_, _ = st.SetupAdmin(ctx, "admin", "password123", "Lab", "")
	cfg, _ := st.GetSettings(ctx)
	cfg.AlertEnabled = true
	cfg.AlertCPU = 80
	cfg.AlertHoldCount = 1
	cfg.NotifyWebhook = hook.URL
	if err := st.UpdateSettings(ctx, cfg); err != nil {
		t.Fatalf("update settings: %v", err)
	}
	node, err := st.CreateNode(ctx, store.NodeUpsertInput{Name: "n1"})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	f.st, f.nodeID = st, node.ID
	f.srv = New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	f.setCPU(95)
	return f
}

func (f *alertRetryFixture) setCPU(cpu float64) {
	now := time.Now()
	f.srv.hub.mu.Lock()
	f.srv.hub.agents[f.nodeID] = &liveAgent{
		nodeID:   f.nodeID,
		lastSeen: now,
		latest:   &model.MetricSnapshot{Timestamp: now.Unix(), CPUPercent: cpu},
	}
	f.srv.hub.mu.Unlock()
}

func (f *alertRetryFixture) cpuAlert(t *testing.T) model.AlertEvent {
	t.Helper()
	active, err := f.st.ListActiveAlerts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range active {
		if a.Kind == "cpu" {
			return a
		}
	}
	t.Fatalf("no active cpu alert: %+v", active)
	return model.AlertEvent{}
}

// Regression: a failed firing notification used to be lost forever because
// notified_at was written but never read back.
func TestFailedAlertNotificationIsRetriedWithBackoff(t *testing.T) {
	f := newAlertRetryFixture(t)
	ctx := context.Background()
	cfg, _ := f.st.GetSettings(ctx)

	f.fail.Store(true)
	f.srv.evaluateAlerts(ctx)
	if got := f.hits.Load(); got != 1 {
		t.Fatalf("first attempt: want 1 webhook call, got %d", got)
	}
	if a := f.cpuAlert(t); a.NotifiedAt != 0 {
		t.Fatalf("failed delivery must leave notified_at=0, got %d", a.NotifiedAt)
	}

	// Not due yet: the next evaluation cycle must not hammer the endpoint.
	f.srv.evaluateAlerts(ctx)
	if got := f.hits.Load(); got != 1 {
		t.Fatalf("retry before backoff elapsed: want 1 call, got %d", got)
	}

	// Still failing after the first backoff: retried once, backoff grows.
	t0 := time.Now()
	f.srv.retryPendingNotifications(ctx, cfg, t0.Add(61*time.Second))
	if got := f.hits.Load(); got != 2 {
		t.Fatalf("first retry: want 2 calls, got %d", got)
	}
	f.srv.retryPendingNotifications(ctx, cfg, t0.Add(62*time.Second))
	if got := f.hits.Load(); got != 2 {
		t.Fatalf("second backoff not honoured: want 2 calls, got %d", got)
	}

	// Endpoint recovers: delivered and marked.
	f.fail.Store(false)
	f.srv.retryPendingNotifications(ctx, cfg, t0.Add(61*time.Second+2*time.Minute+time.Second))
	if got := f.hits.Load(); got != 3 {
		t.Fatalf("successful retry: want 3 calls, got %d", got)
	}
	if a := f.cpuAlert(t); a.NotifiedAt == 0 {
		t.Fatal("delivered alert should have notified_at set")
	}
	f.srv.retryPendingNotifications(ctx, cfg, t0.Add(time.Hour))
	if got := f.hits.Load(); got != 3 {
		t.Fatalf("delivered alert must not be re-sent: got %d calls", got)
	}

	// Resolution of a delivered alert sends the recovery message.
	f.setCPU(10)
	f.srv.evaluateAlerts(ctx)
	if got := f.hits.Load(); got != 4 {
		t.Fatalf("recovery notification: want 4 calls, got %d", got)
	}
}

func TestRecoveryNotSentWhenFiringNeverDelivered(t *testing.T) {
	f := newAlertRetryFixture(t)
	ctx := context.Background()

	f.fail.Store(true)
	f.srv.evaluateAlerts(ctx)
	if got := f.hits.Load(); got != 1 {
		t.Fatalf("want 1 call, got %d", got)
	}
	id := f.cpuAlert(t).ID

	f.fail.Store(false)
	f.setCPU(10)
	f.srv.evaluateAlerts(ctx)
	if got := f.hits.Load(); got != 1 {
		t.Fatalf("orphan recovery message sent: got %d calls", got)
	}
	f.srv.alertMu.Lock()
	_, pending := f.srv.notifyRetry[id]
	f.srv.alertMu.Unlock()
	if pending {
		t.Fatal("retry state should be cleared once the alert resolves")
	}
}
