package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
)

func TestTrafficStateOptimisticLockAndModeSwitch(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "pharos.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ctx := context.Background()

	node, err := st.CreateNode(ctx, NodeUpsertInput{
		Name: "edge-1",
		Traffic: model.TrafficConfig{
			LimitBytes: 100 << 30,
			Mode:       model.TrafficModeBoth,
			ResetDay:   1,
		},
	})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}

	// Agent reads version 0 and accumulates traffic.
	staleSnap, err := st.GetTrafficState(ctx, node.ID)
	if err != nil {
		t.Fatalf("get traffic state: %v", err)
	}
	staleSnap.UsedIn = 10 << 30
	staleSnap.UsedOut = 5 << 30
	if err := st.SaveTrafficState(ctx, node.ID, staleSnap); err != nil {
		t.Fatalf("initial save traffic state: %v", err)
	}

	// Admin calibrates to 20 GiB in "both" mode -> OffsetBytes = +5 GiB, Version increments.
	calib := uint64(20 << 30)
	updated, err := st.UpdateNode(ctx, node.ID, NodeUpsertInput{
		Name: "edge-1",
		Traffic: model.TrafficConfig{
			LimitBytes: 100 << 30,
			Mode:       model.TrafficModeBoth,
			ResetDay:   1,
		},
		CalibrateUsedBytes: &calib,
	})
	if err != nil {
		t.Fatalf("calibrate node: %v", err)
	}
	if updated.Traffic.OffsetBytes != 5<<30 {
		t.Fatalf("expected offset 5GiB, got %d", updated.Traffic.OffsetBytes)
	}

	// Stale agent snapshot (still version 0) MUST NOT overwrite admin's calibration.
	if err := st.SaveTrafficState(ctx, node.ID, staleSnap); !errors.Is(err, ErrStaleTrafficState) {
		t.Fatalf("expected ErrStaleTrafficState, got %v", err)
	}
	cur, err := st.GetTrafficState(ctx, node.ID)
	if err != nil {
		t.Fatalf("reload traffic state: %v", err)
	}
	if cur.OffsetBytes != 5<<30 || cur.Version != 1 {
		t.Fatalf("admin calibration was overwritten: %+v", cur)
	}

	// Switching mode from "both" to "out" without explicit calibration must clear stale offset.
	switched, err := st.UpdateNode(ctx, node.ID, NodeUpsertInput{
		Name: "edge-1",
		Traffic: model.TrafficConfig{
			LimitBytes: 100 << 30,
			Mode:       model.TrafficModeOut,
			ResetDay:   1,
		},
	})
	if err != nil {
		t.Fatalf("switch mode: %v", err)
	}
	if switched.Traffic.OffsetBytes != 0 {
		t.Fatalf("expected offset reset to 0 on mode switch, got %d", switched.Traffic.OffsetBytes)
	}
}

func TestRestoreRejectsEmptyUsersAndBrokenSchema(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "live.db"))
	if err != nil {
		t.Fatalf("open live store: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	if _, err := st.SetupAdmin(ctx, "admin", "password123", "Live", ""); err != nil {
		t.Fatalf("setup admin: %v", err)
	}

	// 1. DB with required tables but 0 admin users must be rejected.
	emptyUsersPath := filepath.Join(dir, "empty-users.db")
	other, err := Open(emptyUsersPath)
	if err != nil {
		t.Fatalf("open empty-users db: %v", err)
	}
	_ = other.Close()
	if err := st.RestoreFromFile(ctx, emptyUsersPath); err == nil {
		t.Fatalf("expected restore of DB with empty users table to fail")
	}

	// 2. DB with mismatched column schema must be rejected.
	badSchemaPath := filepath.Join(dir, "bad-schema.db")
	rawDB, err := sql.Open("sqlite", badSchemaPath)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	_, _ = rawDB.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY, bad_col TEXT);
		INSERT INTO users VALUES (1, 'x');
		CREATE TABLE settings (key TEXT, value TEXT);
		CREATE TABLE nodes (id TEXT, wrong_col TEXT);`)
	_ = rawDB.Close()
	if err := st.RestoreFromFile(ctx, badSchemaPath); err == nil {
		t.Fatalf("expected restore of DB with incompatible columns to fail")
	}

	// Live DB must remain untouched and initialized.
	if init, err := st.IsInitialized(ctx); err != nil || !init {
		t.Fatalf("live DB corrupted after rejected restores: init=%v err=%v", init, err)
	}

	// 3. BackupTo must not destroy existing target file if target path cannot be written.
	existing := filepath.Join(dir, "existing.db")
	if err := os.WriteFile(existing, []byte("keep-me"), 0o600); err != nil {
		t.Fatalf("write existing: %v", err)
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if err := st.BackupTo(cancelCtx, existing); err == nil {
		t.Fatalf("expected canceled backup to fail")
	}
	data, err := os.ReadFile(existing)
	if err != nil || string(data) != "keep-me" {
		t.Fatalf("existing backup was clobbered on failed backup: %q %v", string(data), err)
	}
}

func TestUpdateAdminAccountAndSQLitePragmas(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "pharos.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ctx := context.Background()

	// Verify DSN pragmas are enforced on the opened connection.
	var fk, busy int
	var journal string
	if err := st.db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("expected foreign_keys=1, got %d err=%v", fk, err)
	}
	if err := st.db.QueryRow(`PRAGMA busy_timeout`).Scan(&busy); err != nil || busy != 5000 {
		t.Fatalf("expected busy_timeout=5000, got %d err=%v", busy, err)
	}
	if err := st.db.QueryRow(`PRAGMA journal_mode`).Scan(&journal); err != nil || journal != "wal" {
		t.Fatalf("expected journal_mode=wal, got %q err=%v", journal, err)
	}

	uid, err := st.SetupAdmin(ctx, "admin", "oldpass123", "Pharos", "")
	if err != nil {
		t.Fatalf("setup admin: %v", err)
	}

	// Concurrent password changes with same old password: only one may succeed.
	errCh := make(chan error, 2)
	for _, nextPass := range []string{"newpassAAA", "newpassBBB"} {
		go func(pw string) {
			_, _, e := st.UpdateAdminAccount(ctx, uid, "oldpass123", "", pw, "")
			errCh <- e
		}(nextPass)
	}
	e1, e2 := <-errCh, <-errCh
	if (e1 == nil) == (e2 == nil) {
		t.Fatalf("expected exactly one concurrent password update to succeed, got e1=%v e2=%v", e1, e2)
	}

	// InsertProbeResults must surface non-FK errors (e.g. canceled context) instead of swallowing them.
	node, _ := st.CreateNode(ctx, NodeUpsertInput{Name: "N1"})
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if err := st.InsertProbeResults(canceledCtx, node.ID, []model.ProbeResult{
		{TargetID: "nonexistent", Timestamp: time.Now().Unix(), LatencyMs: 10, Success: true},
	}); err == nil {
		t.Fatalf("expected canceled context error from InsertProbeResults")
	}
}
