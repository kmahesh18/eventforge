package jobs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// Status represents a valid state in the EventForge Phase 2 job state machine.
type Status string

const (
	StatusPending      Status = "pending"
	StatusQueued       Status = "queued"
	StatusRunning      Status = "running"
	StatusRetryWait    Status = "retry_wait"
	StatusSucceeded    Status = "succeeded"
	StatusFailed       Status = "failed"
	StatusCancelled    Status = "cancelled"
	StatusDeadLettered Status = "dead_lettered"
)

// Priority levels (0=low, 1=normal, 2=high, 3=critical).
const (
	PriorityLow      int32 = 0
	PriorityNormal   int32 = 1
	PriorityHigh     int32 = 2
	PriorityCritical int32 = 3
)

// PriorityLabel returns the canonical string name for a numeric priority.
func PriorityLabel(p int32) string {
	switch p {
	case PriorityLow:
		return "low"
	case PriorityHigh:
		return "high"
	case PriorityCritical:
		return "critical"
	default:
		return "normal"
	}
}

// ParsePriority parses a string priority label or returns normal if empty.
func ParsePriority(s string) (int32, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "low", "0":
		return PriorityLow, true
	case "", "normal", "1":
		return PriorityNormal, true
	case "high", "2":
		return PriorityHigh, true
	case "critical", "3":
		return PriorityCritical, true
	default:
		return PriorityNormal, false
	}
}

// ClampPriority clamps a numeric priority to [0, 3].
func ClampPriority(p int32) int32 {
	if p < PriorityLow {
		return PriorityLow
	}
	if p > PriorityCritical {
		return PriorityCritical
	}
	return p
}

// IsTerminal reports whether a status represents a finished logical job state.
func (s Status) IsTerminal() bool {
	return s == StatusSucceeded || s == StatusFailed || s == StatusCancelled || s == StatusDeadLettered
}

// CanTransition enforces the explicit EventForge Phase 2 job state machine:
//
//   pending       -> queued | running | cancelled
//   queued        -> running | cancelled
//   running       -> succeeded | failed | retry_wait | dead_lettered | cancelled | pending (lease reclaim)
//   retry_wait    -> pending (scheduler due) | cancelled
//   failed        -> pending (manual retry)
//   cancelled     -> pending (manual retry)
//   dead_lettered -> pending (manual retry)
//   succeeded     -> (terminal, no transitions)
func CanTransition(from, to Status) bool {
	switch from {
	case StatusPending:
		return to == StatusQueued || to == StatusRunning || to == StatusCancelled
	case StatusQueued:
		return to == StatusRunning || to == StatusCancelled
	case StatusRunning:
		return to == StatusSucceeded ||
			to == StatusFailed ||
			to == StatusRetryWait ||
			to == StatusDeadLettered ||
			to == StatusCancelled ||
			to == StatusPending
	case StatusRetryWait:
		return to == StatusPending || to == StatusCancelled
	case StatusFailed, StatusCancelled, StatusDeadLettered:
		return to == StatusPending
	case StatusSucceeded:
		return false
	default:
		return false
	}
}

// ComputeRequestHash produces a deterministic SHA-256 digest of a job submission
// so idempotency key reuse with a different payload can be detected as a 409 Conflict.
func ComputeRequestHash(jobType string, inputArtifactID string, rawPayload json.RawMessage) (string, error) {
	var normalized any
	if len(rawPayload) > 0 {
		if err := json.Unmarshal(rawPayload, &normalized); err != nil {
			return "", fmt.Errorf("invalid json payload: %w", err)
		}
	} else {
		normalized = map[string]any{}
	}

	canonical, err := json.Marshal(struct {
		Type            string `json:"type"`
		InputArtifactID string `json:"input_artifact_id"`
		Payload         any    `json:"payload"`
	}{
		Type:            jobType,
		InputArtifactID: inputArtifactID,
		Payload:         normalized,
	})
	if err != nil {
		return "", fmt.Errorf("marshal canonical request: %w", err)
	}

	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}
