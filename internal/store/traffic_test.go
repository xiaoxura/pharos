package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
)

func TestTrafficAccountingRebootAndRollover(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	ts := TrafficState{
		LimitBytes: 1000,
		Mode:       model.TrafficModeBoth,
		ResetDay:   15,
	}

	t1 := time.Date(2026, 5, 20, 10, 0, 0, 0, loc)
	// First sample establishes baseline without adding pre-existing boot bytes.
	ts.ApplySample(t1, 5000, 8000)
	if st := ts.ToStats(t1); st.UsedTotal != 0 {
		t.Fatalf("expected 0 used on baseline sample, got %d", st.UsedTotal)
	}

	// Normal incremental delta: +100 in, +200 out => 300 total.
	ts.ApplySample(t1.Add(time.Minute), 5100, 8200)
	if st := ts.ToStats(t1.Add(time.Minute)); st.UsedTotal != 300 || st.RemainingBytes != 700 || st.UsedPercent != 30 {
		t.Fatalf("unexpected stats after delta: %+v", st)
	}

	// Server reboot: raw counters dropped below previous values (40 in, 60 out since boot).
	ts.ApplySample(t1.Add(2*time.Minute), 40, 60)
	if st := ts.ToStats(t1.Add(2 * time.Minute)); st.UsedIn != 140 || st.UsedOut != 260 || st.UsedTotal != 400 {
		t.Fatalf("reboot delta failed: %+v", st)
	}

	// Check billing modes on same counters (UsedIn=140, UsedOut=260).
	ts.Mode = model.TrafficModeOut
	if st := ts.ToStats(t1.Add(2 * time.Minute)); st.UsedTotal != 260 {
		t.Fatalf("mode=out expected 260, got %d", st.UsedTotal)
	}
	ts.Mode = model.TrafficModeIn
	if st := ts.ToStats(t1.Add(2 * time.Minute)); st.UsedTotal != 140 {
		t.Fatalf("mode=in expected 140, got %d", st.UsedTotal)
	}
	ts.Mode = model.TrafficModeMax
	if st := ts.ToStats(t1.Add(2 * time.Minute)); st.UsedTotal != 260 {
		t.Fatalf("mode=max expected 260, got %d", st.UsedTotal)
	}

	// Cross billing reset day (June 15): resets used & offset, re-baselines NIC counters.
	ts.Mode = model.TrafficModeBoth
	ts.OffsetBytes = 50
	tNext := time.Date(2026, 6, 15, 0, 5, 0, 0, loc)
	ts.ApplySample(tNext, 500, 900)
	if st := ts.ToStats(tNext); st.UsedTotal != 0 || st.UsedIn != 0 || st.UsedOut != 0 {
		t.Fatalf("expected reset on new cycle, got %+v", st)
	}

	// Subsequent traffic in new cycle accumulates cleanly.
	ts.ApplySample(tNext.Add(time.Minute), 550, 975)
	if st := ts.ToStats(tNext.Add(time.Minute)); st.UsedTotal != 125 {
		t.Fatalf("expected 125 in new cycle, got %d", st.UsedTotal)
	}
}

func TestCycleBoundsShortMonth(t *testing.T) {
	loc := time.UTC
	// Reset day 31 in Feb 2026 (28 days)
	now := time.Date(2026, 2, 15, 12, 0, 0, 0, loc)
	start, next := CycleBounds(now, 31)
	if start.Month() != time.January || start.Day() != 31 {
		t.Fatalf("unexpected start: %v", start)
	}
	if next.Month() != time.February || next.Day() != 28 {
		t.Fatalf("unexpected next: %v", next)
	}
}

func TestTrafficNoResetCumulativeMode(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	ts := TrafficState{
		LimitBytes: 1000,
		Mode:       model.TrafficModeBoth,
		ResetDay:   0, // never reset
	}

	t1 := time.Date(2026, 5, 20, 10, 0, 0, 0, loc)
	ts.ApplySample(t1, 5000, 8000)
	ts.ApplySample(t1.Add(time.Minute), 5100, 8200)
	ts.OffsetBytes = 50

	// Even 3 months later, ResetDay=0 must NOT reset counters or offset, and exposes BootIn/BootOut.
	tLater := time.Date(2026, 8, 25, 10, 0, 0, 0, loc)
	stBefore := ts.ToStats(tLater)
	if stBefore.ResetDay != 0 || stBefore.NextResetAt != 0 {
		t.Fatalf("expected reset_day=0 & next_reset_at=0, got %+v", stBefore)
	}
	if stBefore.UsedTotal != 350 || stBefore.BootIn != 5100 || stBefore.BootOut != 8200 {
		t.Fatalf("expected cumulative stats preserved across months, got %+v", stBefore)
	}

	// Reboot in a later month still accumulates without resetting.
	ts.ApplySample(tLater, 40, 60)
	stAfter := ts.ToStats(tLater)
	if stAfter.UsedIn != 140 || stAfter.UsedOut != 260 || stAfter.UsedTotal != 450 || stAfter.BootIn != 40 || stAfter.BootOut != 60 {
		t.Fatalf("expected cumulative reboot delta preserved, got %+v", stAfter)
	}
}

func TestTrafficMonthlyRolloverAddMode(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	tJan := time.Date(2026, 1, 15, 10, 0, 0, 0, loc)
	janStart, _ := CycleBounds(tJan, 1)

	ts := TrafficState{
		LimitBytes:      1000,
		Mode:            model.TrafficModeBoth,
		ResetDay:        1,
		MonthlyAddBytes: 1000,
		CycleStart:      janStart.Unix(),
	}

	// Baseline + 300 used in Jan -> remaining 700
	ts.ApplySample(tJan, 5000, 5000)
	ts.ApplySample(tJan.Add(time.Minute), 5100, 5200)
	stJan := ts.ToStats(tJan.Add(2 * time.Minute))
	if stJan.LimitBytes != 1000 || stJan.UsedTotal != 300 || stJan.RemainingBytes != 700 {
		t.Fatalf("unexpected Jan stats: %+v", stJan)
	}

	// Offline read on Feb 5: should project +1000 without resetting used=300
	tFeb := time.Date(2026, 2, 5, 10, 0, 0, 0, loc)
	stFeb := ts.ToStats(tFeb)
	if stFeb.LimitBytes != 2000 || stFeb.UsedTotal != 300 || stFeb.RemainingBytes != 1700 {
		t.Fatalf("expected rollover projection in Feb, got %+v", stFeb)
	}

	// Live sample on Apr 10 (crossed Feb 1, Mar 1, Apr 1 = 3 cycles) + 100 new bytes
	tApr := time.Date(2026, 4, 10, 12, 0, 0, 0, loc)
	ts.ApplySample(tApr, 5150, 5250)
	if ts.LimitBytes != 4000 {
		t.Fatalf("expected committed LimitBytes=4000 after 3 cycles, got %d", ts.LimitBytes)
	}
	stApr := ts.ToStats(tApr)
	if stApr.LimitBytes != 4000 || stApr.UsedTotal != 400 || stApr.RemainingBytes != 3600 {
		t.Fatalf("unexpected Apr rollover stats: %+v", stApr)
	}

	// Month-end clamping: ResetDay=31 from Jan 31 -> Mar 31 crosses Feb 28 & Mar 31 = 2 cycles
	jan31 := time.Date(2026, 1, 31, 0, 0, 0, 0, loc)
	mar31 := time.Date(2026, 3, 31, 0, 0, 0, 0, loc)
	if c := countCycleBoundaries(jan31.Unix(), mar31, 31); c != 2 {
		t.Fatalf("expected 2 boundaries from Jan 31 to Mar 31 (resetDay=31), got %d", c)
	}
}

func TestStoreTrafficMonthlyRolloverPersistence(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "rollover.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	node, err := st.CreateNode(ctx, NodeUpsertInput{
		Name: "rollover-vps",
		Traffic: model.TrafficConfig{
			LimitBytes:      1024,
			Mode:            model.TrafficModeBoth,
			ResetDay:        1,
			MonthlyAddBytes: 1024,
		},
	})
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	if node.Traffic.LimitBytes != 1024 || node.Traffic.MonthlyAddBytes != 1024 || node.Traffic.ResetDay != 1 {
		t.Fatalf("unexpected initial traffic config: %+v", node.Traffic)
	}

	ts, err := st.GetTrafficState(ctx, node.ID)
	if err != nil {
		t.Fatalf("GetTrafficState: %v", err)
	}
	// Simulate rollover across 2 monthly boundaries ending in the current cycle and persist
	now := time.Now()
	curStart, _ := CycleBounds(now, 1)
	twoMonthsAgoStart := curStart.AddDate(0, -2, 0)
	sample1 := twoMonthsAgoStart.Add(24 * time.Hour)
	ts.CycleStart = twoMonthsAgoStart.Unix()
	ts.ApplySample(sample1, 1000, 1000)
	ts.ApplySample(sample1.Add(time.Minute), 1100, 1200)
	ts.ApplySample(now, 1150, 1250) // +2 cycles -> limit 3072, used 400
	if err := st.SaveTrafficState(ctx, node.ID, ts); err != nil {
		t.Fatalf("SaveTrafficState: %v", err)
	}

	// Reload from DB and verify traffic_limit & traffic_monthly_add persisted
	reloaded, err := st.GetTrafficState(ctx, node.ID)
	if err != nil {
		t.Fatalf("GetTrafficState reload: %v", err)
	}
	if reloaded.LimitBytes != 3072 || reloaded.MonthlyAddBytes != 1024 || reloaded.UsedIn != 150 || reloaded.UsedOut != 250 {
		t.Fatalf("unexpected reloaded traffic state: %+v", reloaded)
	}
	gotNode, err := st.GetNode(ctx, node.ID, false)
	if err != nil {
		t.Fatalf("GetNode: %v", err)
	}
	if gotNode.Traffic.LimitBytes != 3072 || gotNode.Traffic.MonthlyAddBytes != 1024 {
		t.Fatalf("expected persisted LimitBytes=3072 & MonthlyAddBytes=1024, got %+v", gotNode.Traffic)
	}
}
