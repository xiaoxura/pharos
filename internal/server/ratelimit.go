package server

import (
	"sync"
	"time"
)

// authRateLimiter tracks failed authentication attempts per client IP with a
// bounded sliding window to prevent brute-force attacks without risking memory growth.
type authRateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	entries map[string][]time.Time
}

func newAuthRateLimiter(limit int, window time.Duration) *authRateLimiter {
	return &authRateLimiter{
		limit:   limit,
		window:  window,
		entries: make(map[string][]time.Time),
	}
}

func (l *authRateLimiter) Allow(key string) (bool, time.Duration) {
	if key == "" {
		return true, 0
	}
	now := time.Now()
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	hits := pruneHits(l.entries[key], cutoff)
	if len(hits) == 0 {
		delete(l.entries, key)
		return true, 0
	}
	l.entries[key] = hits
	if len(hits) >= l.limit {
		retryAfter := hits[0].Add(l.window).Sub(now)
		if retryAfter < time.Second {
			retryAfter = time.Second
		}
		return false, retryAfter
	}
	return true, 0
}

func (l *authRateLimiter) RecordFailure(key string) {
	if key == "" {
		return
	}
	now := time.Now()
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	// Periodically evict stale keys if map grows large under distributed scans.
	if len(l.entries) > 2048 {
		for k, v := range l.entries {
			kept := pruneHits(v, cutoff)
			if len(kept) == 0 {
				delete(l.entries, k)
			} else {
				l.entries[k] = kept
			}
		}
	}

	hits := pruneHits(l.entries[key], cutoff)
	hits = append(hits, now)
	l.entries[key] = hits
}

func (l *authRateLimiter) Reset(key string) {
	if key == "" {
		return
	}
	l.mu.Lock()
	delete(l.entries, key)
	l.mu.Unlock()
}

func pruneHits(hits []time.Time, cutoff time.Time) []time.Time {
	idx := 0
	for idx < len(hits) && hits[idx].Before(cutoff) {
		idx++
	}
	if idx == 0 {
		return hits
	}
	return append([]time.Time(nil), hits[idx:]...)
}
