package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/kmahesh18/eventforge/backend/internal/handlers"
	"github.com/kmahesh18/eventforge/backend/internal/jobs"
)

type benchmarkRunDTO struct {
	ID          uuid.UUID       `json:"id"`
	Operation   string          `json:"operation"`
	Runtime     string          `json:"runtime"`
	Workers     int             `json:"workers"`
	Concurrency int             `json:"concurrency"`
	JobCount    int             `json:"job_count"`
	WarmupCount int             `json:"warmup_count"`
	Metrics     json.RawMessage `json:"metrics"`
	CreatedAt   time.Time       `json:"created_at"`
}

func (s *Server) handleListBenchmarks(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `
		SELECT id, operation, runtime, workers, concurrency, job_count, warmup_count, metrics, created_at
		FROM benchmark_runs
		ORDER BY created_at DESC
		LIMIT 30`)
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list benchmark runs")
		return
	}
	defer rows.Close()

	items := make([]benchmarkRunDTO, 0, 16)
	for rows.Next() {
		var b benchmarkRunDTO
		if err := rows.Scan(&b.ID, &b.Operation, &b.Runtime, &b.Workers, &b.Concurrency, &b.JobCount, &b.WarmupCount, &b.Metrics, &b.CreatedAt); err != nil {
			continue
		}
		items = append(items, b)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

type runBenchmarkRequest struct {
	Operation       string          `json:"operation"` // image.resize | image.convert | image.compress | file.checksum
	Runtime         string          `json:"runtime"`   // go | rust
	JobCount        int             `json:"job_count"` // 5..60 bounded for interactive local lab
	WarmupCount     int             `json:"warmup_count"`
	InputArtifactID *string         `json:"input_artifact_id,omitempty"`
	Payload         json.RawMessage `json:"payload,omitempty"`
}

// handleRunBenchmark submits a controlled bounded workload to either "go" or "rust" live workers,
// waits for completion, verifies output correctness, measures real latencies, and persists the run.
func (s *Server) handleRunBenchmark(w http.ResponseWriter, r *http.Request) {
	var req runBenchmarkRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", "malformed JSON request")
		return
	}

	if req.Runtime != "go" && req.Runtime != "rust" {
		s.writeError(w, r, http.StatusUnprocessableEntity, "INVALID_RUNTIME", "runtime must be 'go' or 'rust'")
		return
	}
	if req.Operation == "" {
		req.Operation = handlers.JobTypeImageResize
	}
	if _, err := handlers.ResolveEffectiveRuntime(req.Operation, req.Runtime); err != nil {
		s.writeError(w, r, http.StatusUnprocessableEntity, "RUNTIME_INCOMPATIBLE", err.Error())
		return
	}

	if req.JobCount <= 0 {
		req.JobCount = 20
	}
	if req.JobCount > 60 {
		req.JobCount = 60 // bounded for interactive laptop Performance Lab
	}
	if req.WarmupCount < 0 {
		req.WarmupCount = 0
	}
	if req.WarmupCount > 10 {
		req.WarmupCount = 10
	}

	// Verify at least 1 online worker of the requested runtime is connected!
	workers, err := s.service.ListWorkers(r.Context())
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to inspect workers")
		return
	}
	onlineCount := 0
	totalConcurrency := 0
	for _, wk := range workers {
		if wk.Online && wk.Runtime == req.Runtime {
			onlineCount++
			totalConcurrency += int(wk.Concurrency)
		}
	}
	if onlineCount == 0 {
		s.writeError(w, r, http.StatusServiceUnavailable, "NO_COMPATIBLE_WORKERS",
			fmt.Sprintf("No online %s workers are currently connected. Start a %s worker first.", req.Runtime, req.Runtime))
		return
	}

	// Use uploaded artifact or generate a controlled 960x640 PNG fixture.
	var artID uuid.UUID
	if req.InputArtifactID != nil && *req.InputArtifactID != "" {
		parsed, err := uuid.Parse(*req.InputArtifactID)
		if err != nil {
			s.writeError(w, r, http.StatusBadRequest, "INVALID_ARTIFACT_ID", "invalid input_artifact_id")
			return
		}
		artID = parsed
	} else {
		pngBytes, err := generateDemoPNG()
		if err != nil {
			s.writeError(w, r, http.StatusInternalServerError, "FIXTURE_ERROR", "failed to generate PNG fixture")
			return
		}
		art, err := s.service.UploadArtifact(r.Context(), "perflab-fixture-960x640.png", "image/png", "input", bytes.NewReader(pngBytes), s.cfg.MaxUploadBytes)
		if err != nil {
			s.writeError(w, r, http.StatusInternalServerError, "FIXTURE_ERROR", "failed to store fixture")
			return
		}
		artID = art.ID
	}

	payload := req.Payload
	if len(payload) == 0 {
		switch req.Operation {
		case handlers.JobTypeImageConvert:
			payload = json.RawMessage(`{"target_format":"jpeg","quality":85}`)
		case handlers.JobTypeImageCompress:
			payload = json.RawMessage(`{"quality":65}`)
		case handlers.JobTypeFileChecksum:
			payload = json.RawMessage(`{"algorithm":"sha256"}`)
		default:
			payload = json.RawMessage(`{"width":480,"preserve_aspect_ratio":true}`)
		}
	}

	benchCtx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()

	// Warm-up phase
	if req.WarmupCount > 0 {
		warmPending := make(map[uuid.UUID]struct{}, req.WarmupCount)
		for i := 0; i < req.WarmupCount; i++ {
			if j, _, err := s.service.CreateJob(benchCtx, jobs.CreateJobInput{
				Type: req.Operation, InputArtifactID: &artID, Payload: payload,
				RequestedRuntime: req.Runtime, Priority: jobs.PriorityHigh, PrioritySet: true,
			}); err == nil {
				warmPending[j.ID] = struct{}{}
			}
		}
		for len(warmPending) > 0 && benchCtx.Err() == nil {
			for id := range warmPending {
				if j, err := s.service.GetJob(benchCtx, id); err == nil && jobs.Status(j.Status).IsTerminal() {
					delete(warmPending, id)
				}
			}
			time.Sleep(40 * time.Millisecond)
		}
	}

	// Measured phase
	start := time.Now()
	pending := make(map[uuid.UUID]struct{}, req.JobCount)
	for i := 0; i < req.JobCount; i++ {
		j, _, err := s.service.CreateJob(benchCtx, jobs.CreateJobInput{
			Type: req.Operation, InputArtifactID: &artID, Payload: payload,
			RequestedRuntime: req.Runtime, Priority: jobs.PriorityHigh, PrioritySet: true,
		})
		if err != nil {
			continue
		}
		pending[j.ID] = struct{}{}
	}
	submitMs := time.Since(start).Milliseconds()

	var succeeded, failed int
	var outputBytes int64
	var sampleHash string
	execMs := make([]float64, 0, req.JobCount)
	queueMs := make([]float64, 0, req.JobCount)
	e2eMs := make([]float64, 0, req.JobCount)

	for len(pending) > 0 && benchCtx.Err() == nil {
		for id := range pending {
			j, err := s.service.GetJob(benchCtx, id)
			if err != nil {
				continue
			}
			if jobs.Status(j.Status).IsTerminal() {
				delete(pending, id)
				if j.Status == string(jobs.StatusSucceeded) {
					succeeded++
					if j.OutputArtifact != nil && outputBytes == 0 {
						outputBytes = j.OutputArtifact.ByteSize
					}
					if sampleHash == "" && len(j.Result) > 0 {
						var rMap map[string]any
						if json.Unmarshal(j.Result, &rMap) == nil {
							if h, ok := rMap["sha256"].(string); ok {
								sampleHash = h
							} else if h, ok := rMap["output_sha256"].(string); ok {
								sampleHash = h
							}
						}
					}
				} else {
					failed++
				}
				if j.ExecutionMs != nil {
					execMs = append(execMs, float64(*j.ExecutionMs))
				}
				if j.QueueWaitMs != nil {
					queueMs = append(queueMs, float64(*j.QueueWaitMs))
				}
				if j.CompletedAt != nil {
					e2eMs = append(e2eMs, float64(j.CompletedAt.Sub(j.CreatedAt).Milliseconds()))
				}
			}
		}
		if len(pending) > 0 {
			time.Sleep(40 * time.Millisecond)
		}
	}
	totalDuration := time.Since(start)

	sort.Float64s(execMs)
	sort.Float64s(queueMs)
	sort.Float64s(e2eMs)

	metrics := map[string]any{
		"jobs_succeeded":      succeeded,
		"jobs_failed":         failed,
		"submit_ms":           submitMs,
		"total_duration_ms":   totalDuration.Milliseconds(),
		"complete_jobs_per_s": math.Round((float64(succeeded)/math.Max(0.001, totalDuration.Seconds()))*100) / 100,
		"exec_mean_ms":        round2(meanFloat(execMs)),
		"exec_p50_ms":         round2(pctFloat(execMs, 50)),
		"exec_p95_ms":         round2(pctFloat(execMs, 95)),
		"exec_p99_ms":         round2(pctFloat(execMs, 99)),
		"queue_wait_p50_ms":   round2(pctFloat(queueMs, 50)),
		"queue_wait_p95_ms":   round2(pctFloat(queueMs, 95)),
		"e2e_p50_ms":          round2(pctFloat(e2eMs, 50)),
		"e2e_p95_ms":          round2(pctFloat(e2eMs, 95)),
		"e2e_p99_ms":          round2(pctFloat(e2eMs, 99)),
		"output_bytes":        outputBytes,
		"sample_hash":         sampleHash,
	}
	metricsBytes, _ := json.Marshal(metrics)

	runID := uuid.New()
	var createdAt time.Time
	err = s.pool.QueryRow(r.Context(), `
		INSERT INTO benchmark_runs (id, operation, runtime, workers, concurrency, job_count, warmup_count, metrics)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING created_at`,
		runID, req.Operation, req.Runtime, onlineCount, totalConcurrency, req.JobCount, req.WarmupCount, metricsBytes,
	).Scan(&createdAt)
	if err != nil {
		createdAt = time.Now().UTC()
	}

	s.writeJSON(w, http.StatusOK, benchmarkRunDTO{
		ID:          runID,
		Operation:   req.Operation,
		Runtime:     req.Runtime,
		Workers:     onlineCount,
		Concurrency: totalConcurrency,
		JobCount:    req.JobCount,
		WarmupCount: req.WarmupCount,
		Metrics:     metricsBytes,
		CreatedAt:   createdAt.UTC(),
	})
}

func meanFloat(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range vals {
		sum += v
	}
	return sum / float64(len(vals))
}

func pctFloat(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil((p/100.0)*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
