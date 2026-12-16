package retry

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"math/rand/v2"
	"time"
)

// FailureClass categorizes why a job execution attempt failed.
type FailureClass string

const (
	ClassTransient  FailureClass = "transient"
	ClassPermanent  FailureClass = "permanent"
	ClassValidation FailureClass = "validation"
	ClassTimeout    FailureClass = "timeout"
	ClassCancelled  FailureClass = "cancelled"
	ClassWorkerLoss FailureClass = "worker_loss"
)

// TransientError wraps a retryable infrastructure or temporary failure.
type TransientError struct {
	Code    string
	Message string
	Err     error
}

func (e *TransientError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return "transient failure"
}

func (e *TransientError) Unwrap() error { return e.Err }

// PermanentError wraps a non-retryable processing failure.
type PermanentError struct {
	Code    string
	Message string
	Err     error
}

func (e *PermanentError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return "permanent failure"
}

func (e *PermanentError) Unwrap() error { return e.Err }

// Policy defines exponential backoff with full jitter and attempt budget.
type Policy struct {
	MaxAttempts       int     `json:"max_attempts"`
	InitialDelayMs    int64   `json:"initial_delay_ms"`
	MaxDelayMs        int64   `json:"max_delay_ms"`
	BackoffMultiplier float64 `json:"backoff_multiplier"`
}

// DefaultPolicy returns the Phase 2 baseline retry policy:
// 5 total attempts, 2s initial delay, 60s max delay, 2x backoff multiplier.
func DefaultPolicy() Policy {
	return Policy{
		MaxAttempts:       5,
		InitialDelayMs:    2000,
		MaxDelayMs:        60000,
		BackoffMultiplier: 2.0,
	}
}

// Normalize fills defaults and clamps bounds to safe ranges.
func (p Policy) Normalize() Policy {
	def := DefaultPolicy()
	if p.MaxAttempts <= 0 {
		p.MaxAttempts = def.MaxAttempts
	}
	if p.MaxAttempts > 20 {
		p.MaxAttempts = 20
	}
	if p.InitialDelayMs <= 0 {
		p.InitialDelayMs = def.InitialDelayMs
	}
	if p.MaxDelayMs <= 0 {
		p.MaxDelayMs = def.MaxDelayMs
	}
	if p.MaxDelayMs < p.InitialDelayMs {
		p.MaxDelayMs = p.InitialDelayMs
	}
	if p.BackoffMultiplier < 1.0 {
		p.BackoffMultiplier = def.BackoffMultiplier
	}
	return p
}

// ParsePolicy parses a JSONB policy column, falling back to DefaultPolicy.
func ParsePolicy(raw []byte) Policy {
	if len(raw) == 0 {
		return DefaultPolicy()
	}
	var p Policy
	if err := json.Unmarshal(raw, &p); err != nil {
		return DefaultPolicy()
	}
	return p.Normalize()
}

// Clock abstracts time.Now for deterministic tests.
type Clock interface {
	Now() time.Time
}

// RealClock uses system UTC time.
type RealClock struct{}

func (RealClock) Now() time.Time { return time.Now().UTC() }

// Rand abstracts random integer generation for deterministic jitter tests.
type Rand interface {
	Int64N(n int64) int64
}

// RealRand uses Go's math/rand/v2 concurrent-safe generator.
type RealRand struct{}

func (RealRand) Int64N(n int64) int64 {
	if n <= 0 {
		return 0
	}
	return rand.Int64N(n)
}

// FullJitterDelay computes exponential backoff with full jitter:
//
//   cap = min(MaxDelay, InitialDelay * BackoffMultiplier^(attempt-1))
//   delay = rand[0, cap]
//
// Attempt is 1-indexed (first failure is attempt 1).
func (p Policy) FullJitterDelay(attempt int, rng Rand) time.Duration {
	p = p.Normalize()
	if attempt < 1 {
		attempt = 1
	}
	if rng == nil {
		rng = RealRand{}
	}

	exp := math.Pow(p.BackoffMultiplier, float64(attempt-1))
	cappedMs := float64(p.InitialDelayMs) * exp
	if math.IsInf(cappedMs, 0) || math.IsNaN(cappedMs) || cappedMs > float64(p.MaxDelayMs) {
		cappedMs = float64(p.MaxDelayMs)
	}
	capInt := int64(math.Round(cappedMs))
	if capInt <= 0 {
		return 0
	}
	jitterMs := rng.Int64N(capInt + 1)
	return time.Duration(jitterMs) * time.Millisecond
}

// NextRetryAt computes the exact UTC timestamp for the next scheduled attempt.
func (p Policy) NextRetryAt(attempt int, clk Clock, rng Rand) (time.Time, time.Duration) {
	if clk == nil {
		clk = RealClock{}
	}
	d := p.FullJitterDelay(attempt, rng)
	return clk.Now().UTC().Add(d), d
}

// ClassifyError maps an execution error into its failure class, machine code,
// and whether automatic retry is allowed.
func ClassifyError(err error, isValidation bool, validationCode string) (FailureClass, string, bool) {
	if err == nil {
		return "", "", false
	}
	if isValidation {
		if validationCode == "" {
			validationCode = "VALIDATION_ERROR"
		}
		return ClassValidation, validationCode, false
	}
	var perm *PermanentError
	if errors.As(err, &perm) {
		code := perm.Code
		if code == "" {
			code = "PERMANENT_ERROR"
		}
		return ClassPermanent, code, false
	}
	var trans *TransientError
	if errors.As(err, &trans) {
		code := trans.Code
		if code == "" {
			code = "TRANSIENT_ERROR"
		}
		return ClassTransient, code, true
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ClassTimeout, "EXECUTION_TIMEOUT", true
	}
	if errors.Is(err, context.Canceled) {
		return ClassCancelled, "EXECUTION_CANCELLED", false
	}
	// Unexpected I/O or runtime errors default to transient so bounded retries can recover.
	return ClassTransient, "EXECUTION_ERROR", true
}
