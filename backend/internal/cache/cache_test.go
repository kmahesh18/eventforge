package cache

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestNoopStoreFallback(t *testing.T) {
	store := NewNoop()
	if store.Enabled() {
		t.Fatal("expected noop store to report Enabled=false")
	}
	var out map[string]int
	called := 0
	err := store.GetOrLoadJSON(context.Background(), "k1", time.Second, &out, func(context.Context) (any, error) {
		called++
		return map[string]int{"jobs": 7}, nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if called != 1 || out["jobs"] != 7 {
		t.Fatalf("expected loader result 7, got %+v (called=%d)", out, called)
	}
}

func TestDistributedLimiterLocalFallbackWhenValkeyDisabled(t *testing.T) {
	lim := NewDistributedLimiter(nil, "api", 1, 2)
	for i := 0; i < 2; i++ {
		ok, _, dist := lim.Allow(context.Background(), "user-1")
		if !ok || dist {
			t.Fatalf("expected local allow on call %d, got ok=%v dist=%v", i, ok, dist)
		}
	}
	ok, retryAfter, dist := lim.Allow(context.Background(), "user-1")
	if ok || dist || retryAfter < 1 {
		t.Fatalf("expected local 429 on 3rd call, got ok=%v retry=%d dist=%v", ok, retryAfter, dist)
	}
}

func TestValkeyCacheAndMultiReplicaRateLimit(t *testing.T) {
	addr := os.Getenv("VALKEY_ADDR")
	if addr == "" {
		t.Skip("VALKEY_ADDR not set; skipping live Valkey integration test")
	}

	ctx := context.Background()
	store := NewValkey(addr, "", 0, 10*time.Second)
	defer store.Close()
	if err := store.Ping(ctx); err != nil {
		t.Fatalf("valkey ping failed: %v", err)
	}

	// 1. Tenant-scoped cache hit, miss, and invalidation
	keyA := ProjectKey("proj-a", "stats")
	keyB := ProjectKey("proj-b", "stats")
	_ = store.Delete(ctx, keyA, keyB)

	loads := 0
	var got map[string]int
	err := store.GetOrLoadJSON(ctx, keyA, 10*time.Second, &got, func(context.Context) (any, error) {
		loads++
		return map[string]int{"total": 42}, nil
	})
	if err != nil || loads != 1 || got["total"] != 42 {
		t.Fatalf("first load failed: err=%v loads=%d got=%+v", err, loads, got)
	}

	var gotCached map[string]int
	err = store.GetOrLoadJSON(ctx, keyA, 10*time.Second, &gotCached, func(context.Context) (any, error) {
		loads++
		return map[string]int{"total": 99}, nil
	})
	if err != nil || loads != 1 || gotCached["total"] != 42 {
		t.Fatalf("expected cache hit (loads=1, total=42), got loads=%d got=%+v", loads, gotCached)
	}

	// Ensure Project B does NOT see Project A's cached value
	var gotB map[string]int
	hitB, err := store.GetJSON(ctx, keyB, &gotB)
	if err != nil || hitB {
		t.Fatalf("expected tenant isolation miss for proj-b, got hit=%v err=%v", hitB, err)
	}

	// Invalidate Project A
	if err := store.Delete(ctx, keyA); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	hitAfterDel, _ := store.GetJSON(ctx, keyA, &gotCached)
	if hitAfterDel {
		t.Fatal("expected cache miss after invalidation")
	}

	// 2. Two independent API replicas sharing one Valkey rate limit (burst=4, rps=0.1)
	replica1 := NewDistributedLimiter(store.Client(), "test-shared-"+time.Now().Format("150405.000"), 0.1, 4)
	replica2 := NewDistributedLimiter(store.Client(), replica1.prefix, 0.1, 4)

	allowedTotal := 0
	for i := 0; i < 6; i++ {
		var ok, dist bool
		if i%2 == 0 {
			ok, _, dist = replica1.Allow(ctx, "tenant-shared")
		} else {
			ok, _, dist = replica2.Allow(ctx, "tenant-shared")
		}
		if !dist {
			t.Fatalf("expected distributed Valkey limiter on iteration %d", i)
		}
		if ok {
			allowedTotal++
		}
	}
	if allowedTotal != 4 {
		t.Fatalf("expected exactly 4 allowed requests across 2 alternating replicas, got %d", allowedTotal)
	}
}
