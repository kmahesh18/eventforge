package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/kmahesh18/eventforge/backend/internal/retry"
)

const JobTypeDebugChaos = "debug.chaos"

// ChaosPayload configures deterministic failure-lab experiments.
// ONLY registered when ENABLE_FAILURE_LAB=true (disabled by default).
type ChaosPayload struct {
	Mode       string `json:"mode"`                   // fail_first_n | permanent_fail | sleep_ms | timeout_cooperative | transient_storage
	FailFirstN int    `json:"fail_first_n,omitempty"` // succeed once attempt > FailFirstN
	SleepMs    int    `json:"sleep_ms,omitempty"`     // cooperative sleep respecting ctx.Done()
}

// ChaosLabHandler is a development-only deterministic reliability test handler.
type ChaosLabHandler struct{}

func NewChaosLabHandler() *ChaosLabHandler { return &ChaosLabHandler{} }

func (h *ChaosLabHandler) Spec() JobTypeSpec {
	return JobTypeSpec{
		Type:                 JobTypeDebugChaos,
		Name:                 "Controlled Failure Lab (Dev Only)",
		Category:             "debug",
		Description:          "Development-only deterministic fault simulator for testing retries, timeouts, and dead-lettering.",
		RequiresInputFile:    false,
		AcceptedContentTypes: []string{},
		Parameters: []ParameterSpec{
			{Name: "mode", Type: "string", Required: true, Default: "fail_first_n", Description: "Simulation mode", Options: []string{"fail_first_n", "permanent_fail", "sleep_ms", "timeout_cooperative", "transient_storage"}},
			{Name: "fail_first_n", Type: "integer", Required: false, Default: 2, Description: "Number of initial attempts that return a transient error before succeeding"},
			{Name: "sleep_ms", Type: "integer", Required: false, Default: 500, Description: "Cooperative processing delay in milliseconds"},
		},
	}
}

func (h *ChaosLabHandler) Validate(raw json.RawMessage, _ *ArtifactInfo) error {
	var p ChaosPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return &ValidationError{Code: "INVALID_PAYLOAD", Message: err.Error()}
	}
	switch p.Mode {
	case "fail_first_n", "permanent_fail", "sleep_ms", "timeout_cooperative", "transient_storage":
		return nil
	default:
		return &ValidationError{Code: "INVALID_CHAOS_MODE", Message: fmt.Sprintf("unsupported chaos mode %q", p.Mode)}
	}
}

func (h *ChaosLabHandler) Execute(ctx context.Context, input ExecutionInput) (ExecutionOutput, error) {
	start := time.Now()
	var p ChaosPayload
	if err := json.Unmarshal(input.Payload, &p); err != nil {
		return ExecutionOutput{}, &ValidationError{Code: "INVALID_PAYLOAD", Message: err.Error()}
	}

	if p.SleepMs > 0 {
		timer := time.NewTimer(time.Duration(p.SleepMs) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ExecutionOutput{}, ctx.Err()
		case <-timer.C:
		}
	}

	switch p.Mode {
	case "fail_first_n":
		if input.AttemptNumber <= p.FailFirstN {
			return ExecutionOutput{}, &retry.TransientError{
				Code:    "SIMULATED_TRANSIENT_FAILURE",
				Message: fmt.Sprintf("simulated transient failure on attempt %d of %d", input.AttemptNumber, p.FailFirstN),
			}
		}
		return ExecutionOutput{
			Result: map[string]any{
				"mode":          p.Mode,
				"succeeded_on":  input.AttemptNumber,
				"processing_ms": time.Since(start).Milliseconds(),
			},
		}, nil

	case "transient_storage":
		return ExecutionOutput{}, &retry.TransientError{
			Code:    "STORAGE_TEMPORARILY_UNAVAILABLE",
			Message: "simulated temporary storage outage",
		}

	case "permanent_fail":
		return ExecutionOutput{}, &retry.PermanentError{
			Code:    "SIMULATED_PERMANENT_FAILURE",
			Message: "simulated non-retryable permanent processing failure",
		}

	case "timeout_cooperative":
		<-ctx.Done()
		return ExecutionOutput{}, ctx.Err()

	case "sleep_ms":
		return ExecutionOutput{
			Result: map[string]any{
				"mode":          p.Mode,
				"slept_ms":      p.SleepMs,
				"attempt":       input.AttemptNumber,
				"processing_ms": time.Since(start).Milliseconds(),
			},
		}, nil

	default:
		return ExecutionOutput{}, &ValidationError{Code: "INVALID_CHAOS_MODE", Message: "unknown mode"}
	}
}
