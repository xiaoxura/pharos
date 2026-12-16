package server

import (
	"sync"
	"time"
)

// authRateLimiter tracks failed and in-flight authentication attempts per client IP
// with a bounded sliding window to prevent brute-force and concurrent burst bypasses.
type authRateLimiter struct {
	mu       sync.Mutex
	limit    int
	window   time.Duration
	entries  map[string][]time.Time
	inFlight map[string]int
}

func newAuthRateLimiter(limit int, window time.Duration) *authRateLimiter {
	return &authRateLimiter{
		limit:    limit,
		window:   window,
		entries:  make(map[string][]time.Time),
		inFlight: make(map[string]int),
	}
}

// TryAcquire atomically checks whether key is within the rate limit and reserves an
// in-flight attempt slot until the returned release callback is invoked.
// Pass failed=true to record the attempt as a failure in the sliding window.
func (l *authRateLimiter) TryAcquire(key string) (bool, time.Duration, func(failed bool)) {
	if key == "" {
		return true, 0, func(bool) {}
	}
	now := time.Now()
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	hits := pruneHits(l.entries[key], cutoff)
	if len(hits) == 0 {
		delete(l.entries, key)
	} else {
		l.entries[key] = hits
	}
	inflight := l.inFlight[key]
	if len(hits)+inflight >= l.limit {
		retryAfter := time.Second
		if len(hits) > 0 {
			if d := hits[0].Add(l.window).Sub(now); d > retryAfter {
				retryAfter = d
			}
		}
		l.mu.Unlock()
		return false, retryAfter, nil
	}
	l.inFlight[key] = inflight + 1
	l.mu.Unlock()

	var once sync.Once
	release := func(failed bool) {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if cur := l.inFlight[key] - 1; cur <= 0 {
				delete(l.inFlight, key)
			} else {
				l.inFlight[key] = cur
			}
			if !failed {
				return
			}
			now := time.Now()
			cutoff := now.Add(-l.window)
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
			h := pruneHits(l.entries[key], cutoff)
			h = append(h, now)
			l.entries[key] = h
		})
	}
	return true, 0, release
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
	if len(hits)+l.inFlight[key] >= l.limit {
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
