package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestAccountSecurityAndMaintenance(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "pharos.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()

	uid, err := st.SetupAdmin(ctx, "admin", "oldpass123", "Pharos", "probe.example.com")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	s1, _, err := st.CreateSession(ctx, uid, time.Hour)
	if err != nil {
		t.Fatalf("session1: %v", err)
	}
	s2, _, err := st.CreateSession(ctx, uid, time.Hour)
	if err != nil {
		t.Fatalf("session2: %v", err)
	}

	// Wrong current password must fail.
	if _, _, err := st.UpdateAdminAccount(ctx, uid, "wrongpass", "", "newpass123", s1); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}

	// Valid password + username update revokes s2 but keeps s1 alive.
	newUser, revoked, err := st.UpdateAdminAccount(ctx, uid, "oldpass123", "rootadmin", "newpass456", s1)
	if err != nil {
		t.Fatalf("UpdateAdminAccount: %v", err)
	}
	if newUser != "rootadmin" || revoked != 1 {
		t.Fatalf("unexpected result: user=%q revoked=%d", newUser, revoked)
	}
	if _, uname, ok, _ := st.ValidateSession(ctx, s1); !ok || uname != "rootadmin" {
		t.Fatalf("expected s1 valid with new username, got ok=%v uname=%q", ok, uname)
	}
	if _, _, ok, _ := st.ValidateSession(ctx, s2); ok {
		t.Fatalf("expected s2 revoked after password change")
	}

	// New password authenticates cleanly.
	if _, uname, err := st.Authenticate(ctx, "rootadmin", "newpass456"); err != nil || uname != "rootadmin" {
		t.Fatalf("auth with new credentials failed: %v", err)
	}

	// System stats & prune
	stats, err := st.GetSystemStats(ctx, uid)
	if err != nil {
		t.Fatalf("GetSystemStats: %v", err)
	}
	if stats.DBSizeBytes <= 0 || stats.ActiveSessions != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if _, err := st.PruneExpiredData(ctx, 7); err != nil {
		t.Fatalf("PruneExpiredData: %v", err)
	}
}
