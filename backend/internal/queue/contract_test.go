package queue

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSharedContractJobMessageV2(t *testing.T) {
	fixturePath := filepath.Join("..", "..", "..", "contracts", "examples", "job_message_v2.json")
	raw, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read shared contract fixture %s: %v", fixturePath, err)
	}

	var msg JobMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		t.Fatalf("unmarshal shared JobMessage fixture: %v", err)
	}

	if msg.SchemaVersion != 2 {
		t.Fatalf("expected schema_version 2, got %d", msg.SchemaVersion)
	}
	if msg.JobID == "" || msg.JobType == "" {
		t.Fatalf("expected non-empty job_id and job_type: %+v", msg)
	}
	if msg.RequestedRuntime != "rust" {
		t.Fatalf("expected requested_runtime rust, got %q", msg.RequestedRuntime)
	}
	if msg.Priority != 2 {
		t.Fatalf("expected priority 2, got %d", msg.Priority)
	}
	if msg.AttemptGeneration != 1 {
		t.Fatalf("expected attempt_generation 1, got %d", msg.AttemptGeneration)
	}
	if msg.EnqueuedAt.IsZero() {
		t.Fatalf("expected non-zero enqueued_at timestamp")
	}

	// Verify round-trip encoding preserves unknown-field tolerance and key fields.
	reencoded, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal JobMessage: %v", err)
	}
	var roundTrip JobMessage
	if err := json.Unmarshal(reencoded, &roundTrip); err != nil {
		t.Fatalf("unmarshal round-trip JobMessage: %v", err)
	}
	if roundTrip.JobID != msg.JobID || roundTrip.RequestedRuntime != msg.RequestedRuntime || roundTrip.Priority != msg.Priority {
		t.Fatalf("round-trip mismatch: got %+v, want %+v", roundTrip, msg)
	}
}

func TestRoutingKeyForRuntimeAndPriority(t *testing.T) {
	cases := []struct {
		runtime  string
		priority int32
		want     string
	}{
		{"auto", 0, "jobs.dispatch.low"},
		{"auto", 1, "jobs.dispatch.normal"},
		{"auto", 2, "jobs.dispatch.high"},
		{"auto", 3, "jobs.dispatch.critical"},
		{"go", 1, "jobs.dispatch.go.normal"},
		{"go", 3, "jobs.dispatch.go.critical"},
		{"rust", 0, "jobs.dispatch.rust.low"},
		{"rust", 2, "jobs.dispatch.rust.high"},
		{"rust", 3, "jobs.dispatch.rust.critical"},
	}

	for _, tc := range cases {
		got := RoutingKeyForRuntimeAndPriority(tc.runtime, tc.priority)
		if got != tc.want {
			t.Errorf("RoutingKeyForRuntimeAndPriority(%q, %d) = %q, want %q", tc.runtime, tc.priority, got, tc.want)
		}
	}
}
