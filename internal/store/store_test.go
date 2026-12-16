package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
)

func TestStoreLifecycle(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "pharos.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	init, err := st.IsInitialized(ctx)
	if err != nil || init {
		t.Fatalf("expected uninitialized, got init=%v err=%v", init, err)
	}

	userID, err := st.SetupAdmin(ctx, "admin", "secret123", "My Pharos", "probe.example.com")
	if err != nil || userID <= 0 {
		t.Fatalf("SetupAdmin failed: id=%d err=%v", userID, err)
	}

	// Second setup must be rejected.
	if _, err := st.SetupAdmin(ctx, "admin2", "secret123", "Hack", ""); !errors.Is(err, ErrAlreadyInitialized) {
		t.Fatalf("expected ErrAlreadyInitialized, got %v", err)
	}

	cfg, err := st.GetSettings(ctx)
	if err != nil || cfg.SiteName != "My Pharos" || cfg.PublicURL != "https://probe.example.com" {
		t.Fatalf("unexpected settings: %+v err=%v", cfg, err)
	}

	// Auth & sessions
	if _, _, err := st.Authenticate(ctx, "admin", "wrong"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}
	uid, uname, err := st.Authenticate(ctx, "admin", "secret123")
	if err != nil || uid != userID || uname != "admin" {
		t.Fatalf("Authenticate failed: %d %s %v", uid, uname, err)
	}
	tok, _, err := st.CreateSession(ctx, uid, time.Hour)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	_, suser, ok, err := st.ValidateSession(ctx, tok)
	if err != nil || !ok || suser != "admin" {
		t.Fatalf("ValidateSession failed: ok=%v user=%s err=%v", ok, suser, err)
	}

	// Nodes & metrics
	node, err := st.CreateNode(ctx, NodeUpsertInput{
		Name:      "Tokyo-01",
		GroupName: "Prod",
		Region:    "JP",
		Note:      "Main edge",
		Traffic: model.TrafficConfig{
			LimitBytes: 1000 << 30,
			Mode:       model.TrafficModeBoth,
			ResetDay:   15,
		},
	})
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	if node.Traffic.LimitBytes != 1000<<30 || node.Traffic.ResetDay != 15 {
		t.Fatalf("unexpected traffic config: %+v", node.Traffic)
	}
	valid, err := st.VerifyAgent(ctx, node.ID, node.Token)
	if err != nil || !valid {
		t.Fatalf("VerifyAgent failed: valid=%v err=%v", valid, err)
	}

	now := time.Now().Unix()
	for i := int64(0); i < 6; i++ {
		err := st.InsertMetric(ctx, node.ID, model.MetricSnapshot{
			Timestamp:   now - (6-i)*10,
			CPUPercent:  float64(20 + i*5),
			MemPercent:  50.0,
			NetInSpeed:  1024 * uint64(i+1),
			NetOutSpeed: 512 * uint64(i+1),
		})
		if err != nil {
			t.Fatalf("InsertMetric: %v", err)
		}
	}

	raw, err := st.QueryMetrics(ctx, node.ID, now-120, 1)
	if err != nil || len(raw) != 6 {
		t.Fatalf("QueryMetrics raw: len=%d err=%v", len(raw), err)
	}
	down, err := st.QueryMetrics(ctx, node.ID, now-120, 30)
	if err != nil || len(down) == 0 || len(down) > 4 {
		t.Fatalf("QueryMetrics downsampled: len=%d err=%v", len(down), err)
	}
}
