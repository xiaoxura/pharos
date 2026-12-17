package store

import (
	"math"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
)

// TrafficState stores both the configured billing rule and live counter state for a node.
type TrafficState struct {
	LimitBytes      uint64
	Mode            string
	ResetDay        int
	MonthlyAddBytes uint64
	CycleStart      int64
	UsedIn          uint64
	UsedOut         uint64
	OffsetBytes     int64
	LastRawIn       uint64
	LastRawOut      uint64
	Version         int64
}

func NormalizeTrafficMode(mode string) string {
	switch mode {
	case model.TrafficModeOut, model.TrafficModeIn, model.TrafficModeMax:
		return mode
	default:
		return model.TrafficModeBoth
	}
}

func NormalizeResetDay(day int) int {
	if day <= 0 {
		return 0 // 0 means never reset (cumulative traffic pack)
	}
	if day > 31 {
		return 31
	}
	return day
}

// CycleBounds returns [start, nextReset) for the billing cycle containing now.
// Callers should check resetDay > 0 before invoking; if <= 0 it falls back to day 1.
func CycleBounds(now time.Time, resetDay int) (time.Time, time.Time) {
	if resetDay <= 0 {
		resetDay = 1
	} else if resetDay > 31 {
		resetDay = 31
	}
	loc := now.Location()
	y, m, _ := now.Date()

	thisMonthReset := clampedDate(y, m, resetDay, loc)
	if !now.Before(thisMonthReset) {
		ny, nm := addMonths(y, m, 1)
		return thisMonthReset, clampedDate(ny, nm, resetDay, loc)
	}
	py, pm := addMonths(y, m, -1)
	return clampedDate(py, pm, resetDay, loc), thisMonthReset
}

func addMonths(y int, m time.Month, delta int) (int, time.Month) {
	total := y*12 + int(m-1) + delta
	ny := total / 12
	nm := total % 12
	if nm < 0 {
		nm += 12
		ny--
	}
	return ny, time.Month(nm + 1)
}

func daysInMonth(y int, m time.Month, loc *time.Location) int {
	return time.Date(y, m+1, 0, 0, 0, 0, 0, loc).Day()
}

func clampedDate(y int, m time.Month, day int, loc *time.Location) time.Time {
	maxDay := daysInMonth(y, m, loc)
	if day > maxDay {
		day = maxDay
	}
	return time.Date(y, m, day, 0, 0, 0, 0, loc)
}

// countCycleBoundaries returns how many monthly resetDay boundaries fall in (prevUnix, curCycleStart].
func countCycleBoundaries(prevUnix int64, curCycleStart time.Time, resetDay int) int {
	if prevUnix <= 0 || resetDay <= 0 {
		return 0
	}
	loc := curCycleStart.Location()
	prevTime := time.Unix(prevUnix, 0).In(loc)
	if !prevTime.Before(curCycleStart) {
		return 0
	}
	_, firstBoundary := CycleBounds(prevTime, resetDay)
	y, m, _ := firstBoundary.Date()
	count := 0
	for step := 0; step < 1200; step++ {
		ny, nm := addMonths(y, m, step)
		b := clampedDate(ny, nm, resetDay, loc)
		if b.After(curCycleStart) {
			break
		}
		count++
	}
	return count
}

func addUint64Sat(a, b uint64) uint64 {
	if math.MaxUint64-a < b {
		return math.MaxUint64
	}
	return a + b
}

// RawUsedForMode returns the counted traffic before manual offset.
func RawUsedForMode(mode string, usedIn, usedOut uint64) uint64 {
	switch NormalizeTrafficMode(mode) {
	case model.TrafficModeOut:
		return usedOut
	case model.TrafficModeIn:
		return usedIn
	case model.TrafficModeMax:
		if usedIn > usedOut {
			return usedIn
		}
		return usedOut
	default:
		return usedIn + usedOut
	}
}

// ToStats computes the derived TrafficStats view for a given wall-clock time.
func (ts TrafficState) ToStats(now time.Time) model.TrafficStats {
	mode := NormalizeTrafficMode(ts.Mode)
	resetDay := NormalizeResetDay(ts.ResetDay)
	monthlyAdd := ts.MonthlyAddBytes
	if resetDay == 0 {
		monthlyAdd = 0
	}

	var cycleStartUnix, nextResetUnix int64
	limitBytes := ts.LimitBytes
	usedIn := ts.UsedIn
	usedOut := ts.UsedOut
	offset := ts.OffsetBytes

	if resetDay == 0 {
		// Cumulative fixed pack (never resets automatically across months).
		cycleStartUnix = ts.CycleStart
		nextResetUnix = 0
	} else {
		cycleStart, nextReset := CycleBounds(now, resetDay)
		cycleStartUnix = cycleStart.Unix()
		nextResetUnix = nextReset.Unix()
		if ts.CycleStart > 0 && ts.CycleStart < cycleStartUnix {
			if monthlyAdd > 0 {
				// Rollover monthly-add mode: never reset used bytes; accumulate monthly quota additions.
				if cycles := countCycleBoundaries(ts.CycleStart, cycleStart, resetDay); cycles > 0 {
					for i := 0; i < cycles; i++ {
						limitBytes = addUint64Sat(limitBytes, monthlyAdd)
					}
				}
			} else {
				// Standard monthly reset: if stored cycle is stale (node offline across reset boundary), show 0.
				usedIn = 0
				usedOut = 0
				offset = 0
			}
		}
	}

	raw := int64(RawUsedForMode(mode, usedIn, usedOut))
	effective := raw + offset
	if effective < 0 {
		effective = 0
	}
	usedTotal := uint64(effective)

	var remaining uint64
	var pct float64
	if limitBytes > 0 {
		if limitBytes > usedTotal {
			remaining = limitBytes - usedTotal
		}
		pct = math.Round(float64(usedTotal)/float64(limitBytes)*10000) / 100
		if pct > 999.9 {
			pct = 999.9
		}
	}

	return model.TrafficStats{
		LimitBytes:      limitBytes,
		Mode:            mode,
		ResetDay:        resetDay,
		MonthlyAddBytes: monthlyAdd,
		CycleStart:      cycleStartUnix,
		NextResetAt:     nextResetUnix,
		UsedIn:          usedIn,
		UsedOut:         usedOut,
		OffsetBytes:     offset,
		UsedTotal:       usedTotal,
		RemainingBytes:  remaining,
		UsedPercent:     pct,
		BootIn:          ts.LastRawIn,
		BootOut:         ts.LastRawOut,
	}
}

// ApplySample updates traffic counters from raw cumulative NIC totals safely across reboots
// and billing cycle rollovers (standard reset, never-reset cumulative, or monthly quota rollover).
func (ts *TrafficState) ApplySample(now time.Time, rawIn, rawOut uint64) {
	ts.Mode = NormalizeTrafficMode(ts.Mode)
	ts.ResetDay = NormalizeResetDay(ts.ResetDay)
	if ts.ResetDay == 0 {
		ts.MonthlyAddBytes = 0
	}

	if ts.ResetDay == 0 {
		if ts.CycleStart == 0 {
			ts.CycleStart = now.Unix()
		}
	} else {
		cycleStart, _ := CycleBounds(now, ts.ResetDay)
		cycleStartUnix := cycleStart.Unix()

		if ts.CycleStart == 0 {
			ts.CycleStart = cycleStartUnix
		} else if ts.CycleStart < cycleStartUnix {
			if ts.MonthlyAddBytes > 0 {
				// Rollover monthly-add mode: accumulate new monthly quota(s) without resetting used traffic.
				if cycles := countCycleBoundaries(ts.CycleStart, cycleStart, ts.ResetDay); cycles > 0 {
					for i := 0; i < cycles; i++ {
						ts.LimitBytes = addUint64Sat(ts.LimitBytes, ts.MonthlyAddBytes)
					}
				}
				ts.CycleStart = cycleStartUnix
			} else {
				// Entered a new billing cycle: reset counters and re-baseline NIC totals.
				ts.CycleStart = cycleStartUnix
				ts.UsedIn = 0
				ts.UsedOut = 0
				ts.OffsetBytes = 0
				ts.LastRawIn = rawIn
				ts.LastRawOut = rawOut
				return
			}
		}
	}

	// First ever sample for this node: establish baseline without counting historical boot bytes.
	if ts.LastRawIn == 0 && ts.LastRawOut == 0 {
		ts.LastRawIn = rawIn
		ts.LastRawOut = rawOut
		return
	}

	var deltaIn, deltaOut uint64
	if rawIn >= ts.LastRawIn {
		deltaIn = rawIn - ts.LastRawIn
	} else {
		// Counter wrapped or server rebooted.
		deltaIn = rawIn
	}

	if rawOut >= ts.LastRawOut {
		deltaOut = rawOut - ts.LastRawOut
	} else {
		// Counter wrapped or server rebooted.
		deltaOut = rawOut
	}

	ts.UsedIn += deltaIn
	ts.UsedOut += deltaOut
	ts.LastRawIn = rawIn
	ts.LastRawOut = rawOut
}
