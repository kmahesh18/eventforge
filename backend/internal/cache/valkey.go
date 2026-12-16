package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"
)

// Stats captures live cache observability counters.
type Stats struct {
	Enabled       bool    `json:"enabled"`
	Healthy       bool    `json:"healthy"`
	Hits          int64   `json:"hits"`
	Misses        int64   `json:"misses"`
	HitRatio      float64 `json:"hit_ratio"`
	Invalidations int64   `json:"invalidations"`
	Errors        int64   `json:"errors"`
	AvgLatencyMs  float64 `json:"avg_latency_ms"`
}

// Store is the cache-aside abstraction used by EventForge services.
// When Valkey is disabled or unavailable, callers transparently fall back to PostgreSQL.
type Store interface {
	Enabled() bool
	Ping(ctx context.Context) error
	GetJSON(ctx context.Context, key string, dest any) (bool, error)
	SetJSON(ctx context.Context, key string, value any, ttl time.Duration) error
	GetOrLoadJSON(ctx context.Context, key string, ttl time.Duration, dest any, loader func(context.Context) (any, error)) error
	Delete(ctx context.Context, keys ...string) error
	DeletePrefix(ctx context.Context, prefix string) error
	Stats(ctx context.Context) Stats
	Client() *redis.Client
	Close() error
}

// NoopStore is used when VALKEY_ADDR is unset so the core app runs without Valkey.
type NoopStore struct{}

func NewNoop() *NoopStore { return &NoopStore{} }

func (n *NoopStore) Enabled() bool                                          { return false }
func (n *NoopStore) Ping(context.Context) error                             { return nil }
func (n *NoopStore) GetJSON(context.Context, string, any) (bool, error)     { return false, nil }
func (n *NoopStore) SetJSON(context.Context, string, any, time.Duration) error { return nil }
func (n *NoopStore) Delete(context.Context, ...string) error                { return nil }
func (n *NoopStore) DeletePrefix(context.Context, string) error             { return nil }
func (n *NoopStore) Client() *redis.Client                                  { return nil }
func (n *NoopStore) Close() error                                           { return nil }
func (n *NoopStore) Stats(context.Context) Stats                            { return Stats{Enabled: false, Healthy: false} }
func (n *NoopStore) GetOrLoadJSON(ctx context.Context, _ string, _ time.Duration, dest any, loader func(context.Context) (any, error)) error {
	val, err := loader(ctx)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dest)
}

// ValkeyStore implements cache-aside with singleflight stampede protection and metrics.
type ValkeyStore struct {
	client     *redis.Client
	defaultTTL time.Duration
	sf         singleflight.Group

	hits          atomic.Int64
	misses        atomic.Int64
	invalidations atomic.Int64
	errCount      atomic.Int64
	opCount       atomic.Int64
	totalNanos    atomic.Int64
}

// NewValkey creates a pooled Valkey/Redis client with bounded dial/read/write timeouts.
func NewValkey(addr, password string, db int, defaultTTL time.Duration) *ValkeyStore {
	if defaultTTL <= 0 {
		defaultTTL = 15 * time.Second
	}
	rdb := redis.NewClient(&redis.Options{
		Addr:         addr,
		Password:     password,
		DB:           db,
		PoolSize:     16,
		MinIdleConns: 2,
		DialTimeout:  1500 * time.Millisecond,
		ReadTimeout:  1000 * time.Millisecond,
		WriteTimeout: 1000 * time.Millisecond,
	})
	return &ValkeyStore{
		client:     rdb,
		defaultTTL: defaultTTL,
	}
}

func (v *ValkeyStore) Enabled() bool        { return true }
func (v *ValkeyStore) Client() *redis.Client { return v.client }
func (v *ValkeyStore) Close() error         { return v.client.Close() }

func (v *ValkeyStore) Ping(ctx context.Context) error {
	cctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	return v.client.Ping(cctx).Err()
}

func (v *ValkeyStore) recordLatency(d time.Duration) {
	v.opCount.Add(1)
	v.totalNanos.Add(d.Nanoseconds())
}

// ProjectKey builds a strict tenant-scoped cache key so data never leaks across projects.
func ProjectKey(projectScope, namespace string) string {
	if projectScope == "" {
		projectScope = "global"
	}
	return fmt.Sprintf("ef:v1:proj:%s:%s", projectScope, namespace)
}

func (v *ValkeyStore) GetJSON(ctx context.Context, key string, dest any) (bool, error) {
	start := time.Now()
	raw, err := v.client.Get(ctx, key).Bytes()
	v.recordLatency(time.Since(start))
	if err != nil {
		if errors.Is(err, redis.Nil) {
			v.misses.Add(1)
			return false, nil
		}
		v.errCount.Add(1)
		return false, err
	}
	if err := json.Unmarshal(raw, dest); err != nil {
		v.errCount.Add(1)
		return false, err
	}
	v.hits.Add(1)
	return true, nil
}

func (v *ValkeyStore) SetJSON(ctx context.Context, key string, value any, ttl time.Duration) error {
	if ttl <= 0 {
		ttl = v.defaultTTL
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	start := time.Now()
	err = v.client.Set(ctx, key, raw, ttl).Err()
	v.recordLatency(time.Since(start))
	if err != nil {
		v.errCount.Add(1)
		return err
	}
	return nil
}

// GetOrLoadJSON implements cache-aside with singleflight stampede protection.
// If Valkey is temporarily unavailable, it falls back cleanly to the loader.
func (v *ValkeyStore) GetOrLoadJSON(ctx context.Context, key string, ttl time.Duration, dest any, loader func(context.Context) (any, error)) error {
	if ok, err := v.GetJSON(ctx, key, dest); err == nil && ok {
		return nil
	}

	rawAny, err, _ := v.sf.Do(key, func() (any, error) {
		val, loadErr := loader(ctx)
		if loadErr != nil {
			return nil, loadErr
		}
		raw, mErr := json.Marshal(val)
		if mErr != nil {
			return nil, mErr
		}
		if ttl <= 0 {
			ttl = v.defaultTTL
		}
		// Best-effort populate cache; never fail the request if Valkey is down.
		_ = v.client.Set(ctx, key, raw, ttl).Err()
		return raw, nil
	})
	if err != nil {
		return err
	}
	return json.Unmarshal(rawAny.([]byte), dest)
}

func (v *ValkeyStore) Delete(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	start := time.Now()
	err := v.client.Del(ctx, keys...).Err()
	v.recordLatency(time.Since(start))
	if err != nil {
		v.errCount.Add(1)
		return err
	}
	v.invalidations.Add(int64(len(keys)))
	return nil
}

func (v *ValkeyStore) DeletePrefix(ctx context.Context, prefix string) error {
	var cursor uint64
	for {
		keys, next, err := v.client.Scan(ctx, cursor, prefix+"*", 100).Result()
		if err != nil {
			v.errCount.Add(1)
			return err
		}
		if len(keys) > 0 {
			if err := v.Delete(ctx, keys...); err != nil {
				return err
			}
		}
		cursor = next
		if cursor == 0 {
			break
		}
	}
	return nil
}

func (v *ValkeyStore) Stats(ctx context.Context) Stats {
	hits := v.hits.Load()
	misses := v.misses.Load()
	total := hits + misses
	ratio := 0.0
	if total > 0 {
		ratio = float64(hits) / float64(total)
	}
	avgMs := 0.0
	ops := v.opCount.Load()
	if ops > 0 {
		avgMs = (float64(v.totalNanos.Load()) / float64(ops)) / 1e6
	}
	healthy := v.Ping(ctx) == nil
	return Stats{
		Enabled:       true,
		Healthy:       healthy,
		Hits:          hits,
		Misses:        misses,
		HitRatio:      ratio,
		Invalidations: v.invalidations.Load(),
		Errors:        v.errCount.Load(),
		AvgLatencyMs:  avgMs,
	}
}
