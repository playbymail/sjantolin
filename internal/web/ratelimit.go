// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"sync"
	"time"
)

// RateLimitConfig defines a per-IP sliding-window request limit.
type RateLimitConfig struct {
	Limit  int
	Window time.Duration
}

// rateLimiter tracks request timestamps per IP address within a rolling window.
// It is safe for concurrent use and uses an injected clock for deterministic tests.
type rateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	clock   func() time.Time
	buckets map[string][]time.Time
	calls   int
}

func newRateLimiter(cfg RateLimitConfig, clock func() time.Time) *rateLimiter {
	return &rateLimiter{
		limit:   cfg.Limit,
		window:  cfg.Window,
		clock:   clock,
		buckets: make(map[string][]time.Time),
	}
}

// Allow consumes one request slot for key if under the limit.
// When denied, retryAfter reports how long until the oldest request expires.
func (l *rateLimiter) Allow(key string) (allowed bool, retryAfter time.Duration) {
	if l == nil || l.limit <= 0 || l.window <= 0 {
		return true, 0
	}

	now := l.clock()
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	l.calls++
	if l.calls%256 == 0 {
		l.pruneLocked(cutoff)
	}

	stamps := l.buckets[key]
	kept := stamps[:0]
	for _, ts := range stamps {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}

	if len(kept) >= l.limit {
		l.buckets[key] = kept
		wait := kept[0].Add(l.window).Sub(now)
		if wait < time.Second {
			wait = time.Second
		}
		return false, wait
	}

	kept = append(kept, now)
	l.buckets[key] = kept
	return true, 0
}

func (l *rateLimiter) pruneLocked(cutoff time.Time) {
	for k, stamps := range l.buckets {
		kept := stamps[:0]
		for _, ts := range stamps {
			if ts.After(cutoff) {
				kept = append(kept, ts)
			}
		}
		if len(kept) == 0 {
			delete(l.buckets, k)
		} else {
			l.buckets[k] = kept
		}
	}
}
