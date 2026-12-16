package httpapi

import (
	"testing"
	"time"
)

func TestTokenBucketAllowAndRefill(t *testing.T) {
	tb := NewTokenBucket(10, 2) // 10 req/s, burst 2

	if ok, _ := tb.Allow(); !ok {
		t.Fatal("1st request should be allowed")
	}
	if ok, _ := tb.Allow(); !ok {
		t.Fatal("2nd request (burst) should be allowed")
	}
	ok, retryAfter := tb.Allow()
	if ok {
		t.Fatal("3rd immediate request should be rate limited")
	}
	if retryAfter < 1 {
		t.Fatalf("expected Retry-After >= 1, got %d", retryAfter)
	}

	time.Sleep(150 * time.Millisecond)
	if ok, _ := tb.Allow(); !ok {
		t.Fatal("request after refill should be allowed")
	}
}
