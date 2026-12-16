package jobs

import (
	"encoding/json"
	"testing"
)

func TestCanTransition(t *testing.T) {
	cases := []struct {
		from Status
		to   Status
		want bool
	}{
		{StatusPending, StatusQueued, true},
		{StatusPending, StatusRunning, true},
		{StatusPending, StatusCancelled, true},
		{StatusPending, StatusSucceeded, false},
		{StatusQueued, StatusRunning, true},
		{StatusQueued, StatusCancelled, true},
		{StatusQueued, StatusPending, false},
		{StatusRunning, StatusSucceeded, true},
		{StatusRunning, StatusFailed, true},
		{StatusRunning, StatusCancelled, true},
		{StatusRunning, StatusPending, true}, // lease reclaim
		{StatusRunning, StatusQueued, false}, // never regress running -> queued
		{StatusSucceeded, StatusQueued, false},
		{StatusSucceeded, StatusRunning, false},
		{StatusSucceeded, StatusCancelled, false},
		{StatusSucceeded, StatusPending, false},
		{StatusFailed, StatusPending, true}, // manual retry
		{StatusFailed, StatusSucceeded, false},
		{StatusCancelled, StatusPending, true}, // manual retry
		{StatusCancelled, StatusRunning, false},
	}

	for _, tc := range cases {
		got := CanTransition(tc.from, tc.to)
		if got != tc.want {
			t.Errorf("CanTransition(%q, %q) = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestComputeRequestHashCanonical(t *testing.T) {
	h1, err := ComputeRequestHash("image.resize", "art-1", json.RawMessage(`{"width":800,"preserve_aspect_ratio":true}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Different key order and whitespace must produce identical canonical hash.
	h2, err := ComputeRequestHash("image.resize", "art-1", json.RawMessage(`{ "preserve_aspect_ratio": true, "width": 800 }`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if h1 != h2 {
		t.Fatalf("expected identical canonical hashes, got %s vs %s", h1, h2)
	}

	// Different payload value must produce different hash.
	h3, err := ComputeRequestHash("image.resize", "art-1", json.RawMessage(`{"width":400,"preserve_aspect_ratio":true}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if h1 == h3 {
		t.Fatalf("expected different hashes for different payloads")
	}
}
