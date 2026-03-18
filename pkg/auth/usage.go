package auth

import (
	"sync"
	"time"
)

// UsageTracker tracks per-subject request counts against configured limits
// using fixed-window counters for per-minute and per-day windows.
type UsageTracker struct {
	mu       sync.Mutex
	counters map[string]*counter
}

type counter struct {
	minuteCount int
	minuteStart time.Time
	dayCount    int
	dayStart    time.Time
}

// NewUsageTracker creates a new usage tracker.
func NewUsageTracker() *UsageTracker {
	return &UsageTracker{
		counters: make(map[string]*counter),
	}
}

// Allow checks whether the subject is within its usage limits and, if so,
// increments the counters. Returns false if the request would exceed a limit.
func (u *UsageTracker) Allow(subject string, limits *Limits) bool {
	if limits == nil || (limits.RequestsPerMinute == 0 && limits.RequestsPerDay == 0) {
		return true
	}

	now := time.Now()
	u.mu.Lock()
	defer u.mu.Unlock()

	c, ok := u.counters[subject]
	if !ok {
		c = &counter{minuteStart: now, dayStart: now}
		u.counters[subject] = c
	}

	// Reset minute window if expired.
	if now.Sub(c.minuteStart) >= time.Minute {
		c.minuteCount = 0
		c.minuteStart = now
	}

	// Reset day window if expired.
	if now.Sub(c.dayStart) >= 24*time.Hour {
		c.dayCount = 0
		c.dayStart = now
	}

	if limits.RequestsPerMinute > 0 && c.minuteCount >= limits.RequestsPerMinute {
		return false
	}
	if limits.RequestsPerDay > 0 && c.dayCount >= limits.RequestsPerDay {
		return false
	}

	c.minuteCount++
	c.dayCount++
	return true
}
