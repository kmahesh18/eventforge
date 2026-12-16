package retry

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

type fixedRand struct{ val int64 }

func (r fixedRand) Int64N(n int64) int64 {
	if r.val >= n {
		return n - 1
	}
	return r.val
}

func TestFullJitterBoundariesAndCap(t *testing.T) {
	pol := Policy{
		MaxAttempts:       5,
		InitialDelayMs:    2000,
		MaxDelayMs:        60000,
		BackoffMultiplier: 2.0,
	}

	// Minimum jitter (rng returns 0) -> 0ms
	if got := pol.FullJitterDelay(1, fixedRand{val: 0}); got != 0 {
		t.Fatalf("attempt 1 min jitter = %v, want 0", got)
	}

	// Maximum jitter (rng returns cap) -> exact exponential cap
	wantCaps := []time.Duration{
		2 * time.Second,
		4 * time.Second,
		8 * time.Second,
		16 * time.Second,
		32 * time.Second,
		60 * time.Second, // capped at MaxDelayMs
		60 * time.Second,
	}
	for i, want := range wantCaps {
		got := pol.FullJitterDelay(i+1, fixedRand{val: 1_000_000})
		if got != want {
			t.Errorf("attempt %d max jitter = %v, want %v", i+1, got, want)
		}
	}

	// Injectable clock deterministic NextRetryAt
	base := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	nextAt, delay := pol.NextRetryAt(2, fixedClock{now: base}, fixedRand{val: 1500})
	if delay != 1500*time.Millisecond {
		t.Fatalf("delay = %v, want 1.5s", delay)
	}
	if !nextAt.Equal(base.Add(1500 * time.Millisecond)) {
		t.Fatalf("nextAt = %v, want %v", nextAt, base.Add(1500*time.Millisecond))
	}
}

func TestClassifyError(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		isVal     bool
		valCode   string
		wantClass FailureClass
		wantRetry bool
	}{
		{"validation", errors.New("bad dims"), true, "INVALID_DIMENSIONS", ClassValidation, false},
		{"permanent", &PermanentError{Code: "CORRUPT", Message: "bad"}, false, "", ClassPermanent, false},
		{"transient", &TransientError{Code: "STORAGE_DOWN", Message: "temp"}, false, "", ClassTransient, true},
		{"timeout", context.DeadlineExceeded, false, "", ClassTimeout, true},
		{"cancelled", context.Canceled, false, "", ClassCancelled, false},
		{"generic_io", errors.New("connection reset"), false, "", ClassTransient, true},
	}

	for _, tc := range cases {
		cls, _, retryable := ClassifyError(tc.err, tc.isVal, tc.valCode)
		if cls != tc.wantClass || retryable != tc.wantRetry {
			t.Errorf("%s: got (%s, retry=%v), want (%s, retry=%v)", tc.name, cls, retryable, tc.wantClass, tc.wantRetry)
		}
	}
}
