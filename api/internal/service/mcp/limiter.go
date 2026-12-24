package mcp

import (
	"sync"
	"time"
)

// Limiter counts the calls of each token in a sliding window.
// It lives in memory, so every replica counts on its own.
type Limiter struct {
	mu     sync.Mutex
	now    func() time.Time
	limit  int
	window time.Duration
	calls  map[int][]time.Time
}

func NewLimiter(limit int, window time.Duration) *Limiter {
	return &Limiter{now: time.Now, limit: limit, window: window, calls: map[int][]time.Time{}}
}

func (l *Limiter) Allow(id int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	recent := make([]time.Time, 0, l.limit)
	for _, t := range l.calls[id] {
		if now.Sub(t) < l.window {
			recent = append(recent, t)
		}
	}
	allowed := len(recent) < l.limit
	if allowed {
		recent = append(recent, now)
	}
	l.calls[id] = recent
	return allowed
}
