package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// tokenBucketLua atomically refills and consumes 1 token in Valkey so multiple
// API replicas share an exact distributed rate limit without race conditions.
var tokenBucketLua = redis.NewScript(`
local key = KEYS[1]
local rate = tonumber(ARGV[1])
local capacity = tonumber(ARGV[2])
local now_ms = tonumber(ARGV[3])
local ttl_ms = tonumber(ARGV[4])

local data = redis.call("HMGET", key, "tokens", "ts")
local tokens = tonumber(data[1])
local last_ts = tonumber(data[2])

if tokens == nil then
  tokens = capacity
  last_ts = now_ms
else
  local elapsed = math.max(0, (now_ms - last_ts) / 1000.0)
  tokens = math.min(capacity, tokens + elapsed * rate)
  last_ts = now_ms
end

local allowed = 0
local retry_after = 0
if tokens >= 1.0 then
  tokens = tokens - 1.0
  allowed = 1
else
  local needed = 1.0 - tokens
  retry_after = math.max(1, math.ceil(needed / rate))
end

redis.call("HMSET", key, "tokens", tokens, "ts", last_ts)
redis.call("PEXPIRE", key, ttl_ms)
return {allowed, retry_after}
`)

type localBucket struct {
	mu       sync.Mutex
	rate     float64
	capacity float64
	tokens   float64
	lastRef  time.Time
}

func (b *localBucket) allow() (bool, int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	elapsed := now.Sub(b.lastRef).Seconds()
	if elapsed > 0 {
		b.tokens = math.Min(b.capacity, b.tokens+elapsed*b.rate)
		b.lastRef = now
	}
	if b.tokens >= 1.0 {
		b.tokens -= 1.0
		return true, 0
	}
	waitSec := int(math.Ceil((1.0 - b.tokens) / b.rate))
	if waitSec < 1 {
		waitSec = 1
	}
	return false, waitSec
}

// DistributedLimiter uses Valkey Lua token buckets when available and falls back
// safely to an in-process per-key token bucket if Valkey is disabled or unreachable.
type DistributedLimiter struct {
	client   *redis.Client
	prefix   string
	rate     float64
	capacity float64

	mu       sync.Mutex
	fallback map[string]*localBucket
}

// NewDistributedLimiter constructs a limiter that shares state across API replicas via Valkey.
func NewDistributedLimiter(client *redis.Client, prefix string, rps float64, burst int) *DistributedLimiter {
	if rps <= 0 {
		rps = 100
	}
	if burst <= 0 {
		burst = int(math.Ceil(rps))
	}
	return &DistributedLimiter{
		client:   client,
		prefix:   prefix,
		rate:     rps,
		capacity: float64(burst),
		fallback: make(map[string]*localBucket),
	}
}

// HashSubject hashes sensitive identifiers (like API key IDs or IPs) so raw credentials
// never appear in Valkey keys.
func HashSubject(subject string) string {
	sum := sha256.Sum256([]byte(subject))
	return hex.EncodeToString(sum[:8])
}

// Allow consumes 1 token for the given scope/subject.
// Returns (allowed, retryAfterSeconds, usedDistributed).
func (d *DistributedLimiter) Allow(ctx context.Context, subject string) (bool, int, bool) {
	if subject == "" {
		subject = "global"
	}
	if d.client != nil {
		key := fmt.Sprintf("ef:v1:rl:%s:%s", d.prefix, HashSubject(subject))
		ttlMs := int64(math.Max(60_000, (d.capacity/d.rate)*2000))
		cctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		defer cancel()
		res, err := tokenBucketLua.Run(cctx, d.client, []string{key},
			d.rate, d.capacity, time.Now().UnixMilli(), ttlMs,
		).Int64Slice()
		if err == nil && len(res) == 2 {
			return res[0] == 1, int(res[1]), true
		}
	}

	// Safe process-local fallback when Valkey is disabled or temporarily unreachable.
	d.mu.Lock()
	b, ok := d.fallback[subject]
	if !ok {
		if len(d.fallback) > 4096 {
			d.fallback = make(map[string]*localBucket)
		}
		b = &localBucket{
			rate:     d.rate,
			capacity: d.capacity,
			tokens:   d.capacity,
			lastRef:  time.Now(),
		}
		d.fallback[subject] = b
	}
	d.mu.Unlock()

	ok, retryAfter := b.allow()
	return ok, retryAfter, false
}
