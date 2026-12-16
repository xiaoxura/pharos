package store

import (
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
