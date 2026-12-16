package httpapi

import (
	"math"
	"sync"
	"time"
)

// TokenBucket is a thread-safe local per-instance token bucket rate limiter.
// Note: Phase 2 uses local in-memory rate limiting suitable for a single local API process.
// Distributed multi-node rate limiting (via Valkey/Redis) is deferred to Phase 7.
type TokenBucket struct {
	mu       sync.Mutex
	rate     float64 // tokens added per second
	capacity float64 // max burst tokens
	tokens   float64
	lastRef  time.Time
}

func NewTokenBucket(rps float64, burst int) *TokenBucket {
	if rps <= 0 {
		rps = 100
	}
	if burst <= 0 {
		burst = int(math.Ceil(rps))
	}
	return &TokenBucket{
		rate:     rps,
		capacity: float64(burst),
		tokens:   float64(burst),
		lastRef:  time.Now(),
	}
}

// Allow attempts to consume 1 token. Returns (allowed, retryAfterSeconds).
func (tb *TokenBucket) Allow() (bool, int) {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(tb.lastRef).Seconds()
	if elapsed > 0 {
		tb.tokens = math.Min(tb.capacity, tb.tokens+elapsed*tb.rate)
		tb.lastRef = now
	}

	if tb.tokens >= 1.0 {
		tb.tokens -= 1.0
		return true, 0
	}

	needed := 1.0 - tb.tokens
	waitSec := int(math.Ceil(needed / tb.rate))
	if waitSec < 1 {
		waitSec = 1
	}
	return false, waitSec
}
