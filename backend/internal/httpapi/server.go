package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kmahesh18/eventforge/backend/internal/auth"
	"github.com/kmahesh18/eventforge/backend/internal/cache"
	"github.com/kmahesh18/eventforge/backend/internal/config"
	"github.com/kmahesh18/eventforge/backend/internal/events"
	"github.com/kmahesh18/eventforge/backend/internal/handlers"
	"github.com/kmahesh18/eventforge/backend/internal/jobs"
	"github.com/kmahesh18/eventforge/backend/internal/observability"
	"github.com/kmahesh18/eventforge/backend/internal/queue"
	"github.com/kmahesh18/eventforge/backend/internal/retry"
	"github.com/kmahesh18/eventforge/backend/internal/scheduler"
	"github.com/kmahesh18/eventforge/backend/internal/storage"
	"github.com/kmahesh18/eventforge/backend/internal/streaming"
	"github.com/kmahesh18/eventforge/backend/internal/webhooks"
	"github.com/kmahesh18/eventforge/backend/internal/workflows"
)

// Server wires the versioned EventForge REST API and Server-Sent Events stream.
type Server struct {
	cfg            config.Config
	pool           *pgxpool.Pool
	service        *jobs.Service
	registry       *handlers.Registry
	hub            *events.Hub
	authSvc        *auth.Service
	schedSvc       *scheduler.Service
	wfEngine       *workflows.Engine
	webhookSvc     *webhooks.Service
	cacheStore     cache.Store
	distAPILimiter *cache.DistributedLimiter
	apiLimiter     *TokenBucket
	submitLimiter  *TokenBucket
	loginLimiter   *TokenBucket
	logger         *slog.Logger
}

func NewServer(
	cfg config.Config,
	pool *pgxpool.Pool,
	service *jobs.Service,
	registry *handlers.Registry,
	hub *events.Hub,
	logger *slog.Logger,
) *Server {
	var authSvc *auth.Service
	var schedSvc *scheduler.Service
	var wfEngine *workflows.Engine
	var webhookSvc *webhooks.Service
	if pool != nil {
		authSvc = auth.NewService(pool)
		webhookSvc = webhooks.NewService(pool)
		wfEngine = workflows.NewEngine(pool, service, webhookSvc.EnqueueEvent)
		schedSvc = scheduler.NewService(pool, service, func(ctx context.Context, projID, wfID uuid.UUID, artID *uuid.UUID, params json.RawMessage, trig string) (uuid.UUID, error) {
			run, err := wfEngine.StartRun(ctx, projID, wfID, artID, params, trig)
			return run.ID, err
		}, webhookSvc.EnqueueEvent)
	}
	var cacheStore cache.Store = cache.NewNoop()
	if strings.TrimSpace(cfg.ValkeyAddr) != "" {
		cacheStore = cache.NewValkey(cfg.ValkeyAddr, cfg.ValkeyPassword, cfg.ValkeyDB, cfg.CacheTTL)
	}
	distAPILimiter := cache.NewDistributedLimiter(cacheStore.Client(), "api", cfg.APIRateLimitRPS, cfg.APIRateLimitBurst)
	return &Server{
		cfg:            cfg,
		pool:           pool,
		service:        service,
		registry:       registry,
		hub:            hub,
		authSvc:        authSvc,
		schedSvc:       schedSvc,
		wfEngine:       wfEngine,
		webhookSvc:     webhookSvc,
		cacheStore:     cacheStore,
		distAPILimiter: distAPILimiter,
		apiLimiter:     NewTokenBucket(cfg.APIRateLimitRPS, cfg.APIRateLimitBurst),
		submitLimiter:  NewTokenBucket(cfg.JobSubmitRateLimitRPS, cfg.JobSubmitRateLimitBurst),
		loginLimiter:   NewTokenBucket(2, 10),
		logger:         logger,
	}
}

// Router builds the Chi HTTP handler with middleware and all v1 routes.
func (s *Server) Router() http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(observability.HTTPTracingMiddleware("eventforge-api"))
	r.Use(observability.HTTPMetricsMiddleware)
	r.Use(s.corsMiddleware)
	r.Use(s.loggingMiddleware)

	r.Get("/healthz", s.handleHealthz)
	r.Get("/readyz", s.handleReadyz)
	r.Handle("/metrics", observability.MetricsHandler())

	r.Route("/api/v1", func(r chi.Router) {
		r.Use(s.authContextMiddleware)

		// Long-lived SSE stream, streaming ZIP downloads, and Performance Lab benchmark runs.
		r.Get("/events/stream", s.handleEventStream)
		r.Get("/batches/{id}/download", s.handleDownloadBatchZip)
		r.Post("/benchmarks/run", s.handleRunBenchmark)

		// Standard REST endpoints with distributed/local token-bucket rate limiting and 30s timeout.
		r.Group(func(r chi.Router) {
			r.Use(s.rateLimitMiddleware(s.apiLimiter))
			r.Use(middleware.Timeout(30 * time.Second))

			s.registerPhase4Routes(r)
			s.registerPhase5Routes(r)
			s.registerPhase6Routes(r)

			r.Get("/job-types", s.handleListJobTypes)
			r.Get("/benchmarks", s.handleListBenchmarks)

			r.Post("/artifacts", s.handleUploadArtifact)
			r.Get("/artifacts/{id}", s.handleGetArtifact)
			r.Get("/artifacts/{id}/download", s.handleDownloadArtifact)

			r.Post("/jobs", s.handleCreateJob)
			r.Get("/jobs", s.handleListJobs)
			r.Get("/jobs/{id}", s.handleGetJob)
			r.Get("/jobs/{id}/events", s.handleListJobEvents)
			r.Post("/jobs/{id}/cancel", s.handleCancelJob)
			r.Post("/jobs/{id}/retry", s.handleRetryJob)

			r.Post("/batches", s.handleCreateBatch)
			r.Get("/batches", s.handleListBatches)
			r.Get("/batches/{id}", s.handleGetBatch)
			r.Post("/batches/{id}/cancel", s.handleCancelBatch)
			r.Post("/batches/{id}/retry-failed", s.handleRetryBatchFailed)

			r.Get("/dead-letters", s.handleListDeadLetters)
			r.Post("/dead-letters/{id}/replay", s.handleReplayDeadLetter)
			r.Post("/dead-letters/replay-batch", s.handleReplayDeadLetterBatch)

			r.Post("/demo", s.handleRunDemoJob)

			r.Get("/workers", s.handleListWorkers)
			r.Get("/queues", s.handleGetQueues)
			r.Get("/statistics", s.handleGetStatistics)
		})
	})

	return r
}

type apiError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	s.writeJSON(w, status, map[string]any{
		"error": apiError{
			Code:      code,
			Message:   message,
			RequestID: middleware.GetReqID(r.Context()),
		},
	})
}

func (s *Server) rateLimitMiddleware(tb *TokenBucket) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			allowed, retryAfter := tb.Allow()
			if !allowed {
				w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
				s.writeError(w, r, http.StatusTooManyRequests, "RATE_LIMITED", "API rate limit exceeded; retry shortly")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"time":   time.Now().UTC(),
	})
}

func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	dbOK := s.pool.Ping(ctx) == nil
	qStats := queue.InspectQueue(ctx, s.cfg.RabbitMgmt, s.cfg.RabbitMQURL, s.cfg.RabbitQueueName+".normal")
	ready := dbOK && qStats.BrokerReachable

	status := http.StatusOK
	if !ready {
		status = http.StatusServiceUnavailable
	}
	s.writeJSON(w, status, map[string]any{
		"ready":      ready,
		"postgresql": dbOK,
		"rabbitmq":   qStats.BrokerReachable,
		"time":       time.Now().UTC(),
	})
}

func (s *Server) handleListJobTypes(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"items": s.registry.Specs(),
	})
}

func (s *Server) handleUploadArtifact(w http.ResponseWriter, r *http.Request) {
	maxBody := s.cfg.MaxUploadBytes + (1 << 20)
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)

	if err := r.ParseMultipartForm(8 << 20); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_MULTIPART", fmt.Sprintf("failed to parse multipart upload: %v", err))
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	file, header, err := r.FormFile("file")
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "MISSING_FILE", "multipart form field 'file' is required")
		return
	}
	defer file.Close()

	sniffBuf := make([]byte, 512)
	n, readErr := io.ReadFull(file, sniffBuf)
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		s.writeError(w, r, http.StatusBadRequest, "READ_ERROR", "unable to read uploaded file")
		return
	}
	sniffed := sniffBuf[:n]
	detectedType := http.DetectContentType(sniffed)
	if idx := strings.Index(detectedType, ";"); idx != -1 {
		detectedType = strings.TrimSpace(detectedType[:idx])
	}
	// Preserve text/csv when client uploads a .csv file detected as text/plain.
	if detectedType == "text/plain" && strings.HasSuffix(strings.ToLower(header.Filename), ".csv") {
		detectedType = "text/csv"
	}

	combinedReader := io.MultiReader(bytes.NewReader(sniffed), file)
	filename := filepath.Base(header.Filename)
	if filename == "" || filename == "." || filename == "/" {
		filename = "upload.bin"
	}

	p, ok := s.enforceTenantPermission(w, r, auth.PermArtifactsWrite)
	if !ok {
		return
	}
	art, err := s.service.UploadArtifact(r.Context(), filename, detectedType, "input", combinedReader, s.cfg.MaxUploadBytes)
	if err != nil {
		if errors.Is(err, storage.ErrTooLarge) {
			s.writeError(w, r, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", fmt.Sprintf("uploaded file exceeds maximum limit of %d bytes", s.cfg.MaxUploadBytes))
			return
		}
		s.logger.Error("upload artifact failed", "error", err)
		s.writeError(w, r, http.StatusInternalServerError, "UPLOAD_FAILED", "failed to persist uploaded artifact")
		return
	}
	if p != nil {
		s.tagResourceProject(r.Context(), "artifacts", art.ID, p.ProjectID)
	}

	s.writeJSON(w, http.StatusCreated, art)
}

func (s *Server) handleGetArtifact(w http.ResponseWriter, r *http.Request) {
	p, ok := s.enforceTenantPermission(w, r, auth.PermArtifactsRead)
	if !ok {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_UUID", "invalid artifact id")
		return
	}
	if p != nil && !s.verifyResourceProject(r.Context(), "artifacts", id, p.ProjectID) {
		s.writeError(w, r, http.StatusForbidden, "FORBIDDEN", "artifact does not belong to active project")
		return
	}
	art, _, err := s.service.GetArtifact(r.Context(), id)
	if err != nil {
		if errors.Is(err, jobs.ErrNotFound) {
			s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", "artifact not found")
			return
		}
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load artifact")
		return
	}
	s.writeJSON(w, http.StatusOK, art)
}

func (s *Server) handleDownloadArtifact(w http.ResponseWriter, r *http.Request) {
	p, ok := s.enforceTenantPermission(w, r, auth.PermArtifactsRead)
	if !ok {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_UUID", "invalid artifact id")
		return
	}
	if p != nil && !s.verifyResourceProject(r.Context(), "artifacts", id, p.ProjectID) {
		s.writeError(w, r, http.StatusForbidden, "FORBIDDEN", "artifact does not belong to active project")
		return
	}
	art, storageKey, err := s.service.GetArtifact(r.Context(), id)
	if err != nil {
		if errors.Is(err, jobs.ErrNotFound) {
			s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", "artifact not found")
			return
		}
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load artifact metadata")
		return
	}

	rc, err := s.service.OpenArtifact(r.Context(), storageKey)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			s.writeError(w, r, http.StatusNotFound, "FILE_MISSING", "artifact binary is no longer present on disk")
			return
		}
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to open artifact")
		return
	}
	defer rc.Close()

	disposition := "attachment"
	if r.URL.Query().Get("inline") == "1" {
		disposition = "inline"
	}
	safeName := strings.ReplaceAll(filepath.Base(art.OriginalFilename), `"`, "")
	w.Header().Set("Content-Type", art.ContentType)
	w.Header().Set("Content-Length", strconv.FormatInt(art.ByteSize, 10))
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disposition, safeName))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}

// flexPriority accepts either a JSON string ("low"|"normal"|"high"|"critical") or integer (0..3).
type flexPriority struct {
	Value int32
	Set   bool
}

func (p *flexPriority) UnmarshalJSON(data []byte) error {
	var str string
	if err := json.Unmarshal(data, &str); err == nil {
		v, ok := jobs.ParsePriority(str)
		if !ok {
			return fmt.Errorf("invalid priority %q; expected low, normal, high, or critical", str)
		}
		p.Value = v
		p.Set = true
		return nil
	}
	var num int32
	if err := json.Unmarshal(data, &num); err == nil {
		p.Value = jobs.ClampPriority(num)
		p.Set = true
		return nil
	}
	return errors.New("priority must be a string (low, normal, high, critical) or integer (0-3)")
}

type createJobRequest struct {
	Type             string          `json:"type"`
	Payload          json.RawMessage `json:"payload"`
	InputArtifactID  *string         `json:"input_artifact_id,omitempty"`
	Priority         flexPriority    `json:"priority,omitempty"`
	RequestedRuntime string          `json:"requested_runtime,omitempty"`
	MaxAttempts      int32           `json:"max_attempts,omitempty"`
	RetryPolicy      *retry.Policy   `json:"retry_policy,omitempty"`
	TimeoutSeconds   int32           `json:"timeout_seconds,omitempty"`
	IdempotencyKey   string          `json:"idempotency_key,omitempty"`
}

func (s *Server) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	if allowed, retryAfter := s.submitLimiter.Allow(); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		s.writeError(w, r, http.StatusTooManyRequests, "SUBMIT_RATE_LIMITED", "Job submission rate limit exceeded")
		return
	}
	if _, err := s.service.CheckBacklogCapacity(r.Context(), s.cfg.MaxPendingJobs); errors.Is(err, jobs.ErrBackpressure) {
		w.Header().Set("Retry-After", "5")
		s.writeError(w, r, http.StatusTooManyRequests, "QUEUE_BACKLOG_FULL", fmt.Sprintf("Active queue backlog reached limit (%d); try again shortly", s.cfg.MaxPendingJobs))
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req createJobRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", fmt.Sprintf("malformed JSON body: %v", err))
		return
	}

	var inputArtID *uuid.UUID
	if req.InputArtifactID != nil && strings.TrimSpace(*req.InputArtifactID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(*req.InputArtifactID))
		if err != nil {
			s.writeError(w, r, http.StatusBadRequest, "INVALID_ARTIFACT_ID", "input_artifact_id must be a valid UUID")
			return
		}
		inputArtID = &parsed
	}

	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idemKey == "" {
		idemKey = strings.TrimSpace(req.IdempotencyKey)
	}

	p, ok := s.enforceTenantPermission(w, r, auth.PermJobsWrite)
	if !ok {
		return
	}
	if p != nil && inputArtID != nil && !s.verifyResourceProject(r.Context(), "artifacts", *inputArtID, p.ProjectID) {
		s.writeError(w, r, http.StatusForbidden, "FORBIDDEN", "input artifact does not belong to active project")
		return
	}

	jobDTO, replayed, err := s.service.CreateJob(r.Context(), jobs.CreateJobInput{
		Type:             strings.TrimSpace(req.Type),
		Payload:          req.Payload,
		InputArtifactID:  inputArtID,
		Priority:         req.Priority.Value,
		PrioritySet:      req.Priority.Set,
		RequestedRuntime: req.RequestedRuntime,
		MaxAttempts:      req.MaxAttempts,
		RetryPolicy:      req.RetryPolicy,
		TimeoutSeconds:   req.TimeoutSeconds,
		IdempotencyKey:   idemKey,
	})
	if err != nil {
		var vErr *handlers.ValidationError
		if errors.As(err, &vErr) {
			s.writeError(w, r, http.StatusUnprocessableEntity, vErr.Code, vErr.Message)
			return
		}
		if errors.Is(err, jobs.ErrIdempotencyConflict) {
			s.writeError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", err.Error())
			return
		}
		s.logger.Error("create job failed", "error", err)
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to create job")
		return
	}
	if p != nil {
		s.tagResourceProject(r.Context(), "jobs", jobDTO.ID, p.ProjectID)
	}
	traceID := observability.TraceIDFromContext(r.Context())
	if traceID != "" && s.pool != nil {
		_, _ = s.pool.Exec(r.Context(), `UPDATE jobs SET trace_id = $2 WHERE id = $1`, jobDTO.ID, traceID)
	}
	observability.DefaultMetrics().JobsSubmittedTotal.WithLabelValues(jobDTO.Type, jobDTO.RequestedRuntime).Inc()
	projScope := "global"
	projIDStr := ""
	if p != nil && p.ProjectID != uuid.Nil {
		projScope = p.ProjectID.String()
		projIDStr = p.ProjectID.String()
	}
	if s.cacheStore != nil && s.cacheStore.Enabled() {
		_ = s.cacheStore.Delete(r.Context(), cache.ProjectKey(projScope, "statistics"))
		observability.DefaultMetrics().CacheInvalidations.Inc()
	}
	if s.pool != nil && !replayed {
		_ = streaming.EnqueueEvent(r.Context(), s.pool, s.cfg.KafkaTopic, streaming.EventEnvelope{
			EventType:  "job.submitted",
			ProjectID:  projIDStr,
			ResourceID: jobDTO.ID.String(),
			JobType:    jobDTO.Type,
			Runtime:    jobDTO.RequestedRuntime,
			TraceID:    traceID,
		})
	}

	if replayed {
		w.Header().Set("Idempotency-Replayed", "true")
		s.writeJSON(w, http.StatusOK, jobDTO)
		return
	}
	s.writeJSON(w, http.StatusAccepted, jobDTO)
}

func (s *Server) handleRunDemoJob(w http.ResponseWriter, r *http.Request) {
	p, ok := s.enforceTenantPermission(w, r, auth.PermJobsWrite)
	if !ok {
		return
	}
	pngBytes, err := generateDemoPNG()
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "DEMO_ASSET_ERROR", "failed to generate demo image")
		return
	}
	art, err := s.service.UploadArtifact(r.Context(), "eventforge-editorial-sample.png", "image/png", "input", bytes.NewReader(pngBytes), s.cfg.MaxUploadBytes)
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "DEMO_UPLOAD_ERROR", "failed to store demo asset")
		return
	}
	if p != nil {
		s.tagResourceProject(r.Context(), "artifacts", art.ID, p.ProjectID)
	}
	artID := art.ID
	jobDTO, _, err := s.service.CreateJob(r.Context(), jobs.CreateJobInput{
		Type:            handlers.JobTypeImageResize,
		InputArtifactID: &artID,
		Priority:        jobs.PriorityNormal,
		PrioritySet:     true,
		Payload:         json.RawMessage(`{"width":480,"preserve_aspect_ratio":true}`),
	})
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "DEMO_JOB_ERROR", fmt.Sprintf("failed to submit demo job: %v", err))
		return
	}
	if p != nil {
		s.tagResourceProject(r.Context(), "jobs", jobDTO.ID, p.ProjectID)
	}
	s.writeJSON(w, http.StatusAccepted, jobDTO)
}

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	p, ok := s.enforceTenantPermission(w, r, auth.PermJobsRead)
	if !ok {
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))

	var prio *int32
	if rawPrio := strings.TrimSpace(q.Get("priority")); rawPrio != "" {
		if v, ok := jobs.ParsePriority(rawPrio); ok {
			prio = &v
		}
	}
	var batchID *uuid.UUID
	if rawBatch := strings.TrimSpace(q.Get("batch_id")); rawBatch != "" {
		if parsed, err := uuid.Parse(rawBatch); err == nil {
			batchID = &parsed
		}
	}

	if p != nil && p.ProjectID != uuid.Nil && s.pool != nil {
		if limit <= 0 || limit > 100 {
			limit = 20
		}
		if offset < 0 {
			offset = 0
		}
		statusFilter := strings.TrimSpace(q.Get("status"))
		typeFilter := strings.TrimSpace(q.Get("type"))
		searchFilter := strings.TrimSpace(q.Get("q"))
		var total int64
		_ = s.pool.QueryRow(r.Context(), `
			SELECT COUNT(*) FROM jobs
			WHERE project_id = $1
			  AND ($2 = '' OR status = $2)
			  AND ($3 = '' OR type = $3)
			  AND ($4::uuid IS NULL OR batch_id = $4)
			  AND ($5 = '' OR id::text ILIKE '%' || $5 || '%' OR type ILIKE '%' || $5 || '%')
		`, p.ProjectID, statusFilter, typeFilter, batchID, searchFilter).Scan(&total)

		rows, qErr := s.pool.Query(r.Context(), `
			SELECT id FROM jobs
			WHERE project_id = $1
			  AND ($2 = '' OR status = $2)
			  AND ($3 = '' OR type = $3)
			  AND ($4::uuid IS NULL OR batch_id = $4)
			  AND ($5 = '' OR id::text ILIKE '%' || $5 || '%' OR type ILIKE '%' || $5 || '%')
			ORDER BY created_at DESC
			LIMIT $6 OFFSET $7
		`, p.ProjectID, statusFilter, typeFilter, batchID, searchFilter, limit, offset)
		if qErr != nil {
			s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list project jobs")
			return
		}
		items := make([]jobs.JobDTO, 0)
		for rows.Next() {
			var jid uuid.UUID
			if rows.Scan(&jid) == nil {
				if dto, gErr := s.service.GetJob(r.Context(), jid); gErr == nil {
					items = append(items, dto)
				}
			}
		}
		rows.Close()
		s.writeJSON(w, http.StatusOK, map[string]any{
			"items":  items,
			"total":  total,
			"limit":  limit,
			"offset": offset,
		})
		return
	}

	res, err := s.service.ListJobs(r.Context(), jobs.ListJobsFilter{
		Status:   strings.TrimSpace(q.Get("status")),
		Type:     strings.TrimSpace(q.Get("type")),
		Priority: prio,
		BatchID:  batchID,
		Search:   strings.TrimSpace(q.Get("q")),
		SortBy:   strings.TrimSpace(q.Get("sort")),
		Order:    strings.TrimSpace(q.Get("order")),
		Limit:    limit,
		Offset:   offset,
	})
	if err != nil {
		s.logger.Error("list jobs failed", "error", err)
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list jobs")
		return
	}
	s.writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	p, ok := s.enforceTenantPermission(w, r, auth.PermJobsRead)
	if !ok {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_UUID", "invalid job id")
		return
	}
	if p != nil && !s.verifyResourceProject(r.Context(), "jobs", id, p.ProjectID) {
		s.writeError(w, r, http.StatusForbidden, "FORBIDDEN", "job does not belong to active project")
		return
	}
	dto, err := s.service.GetJob(r.Context(), id)
	if err != nil {
		if errors.Is(err, jobs.ErrNotFound) {
			s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", "job not found")
			return
		}
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to fetch job")
		return
	}
	s.writeJSON(w, http.StatusOK, dto)
}

func (s *Server) handleListJobEvents(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_UUID", "invalid job id")
		return
	}
	evs, err := s.service.ListJobEvents(r.Context(), id)
	if err != nil {
		if errors.Is(err, jobs.ErrNotFound) {
			s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", "job not found")
			return
		}
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to fetch job events")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": evs})
}

func (s *Server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_UUID", "invalid job id")
		return
	}
	dto, err := s.service.CancelJob(r.Context(), id)
	if err != nil {
		if errors.Is(err, jobs.ErrNotFound) {
			s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", "job not found")
			return
		}
		if errors.Is(err, jobs.ErrInvalidTransition) {
			s.writeError(w, r, http.StatusConflict, "INVALID_STATE_TRANSITION", err.Error())
			return
		}
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to cancel job")
		return
	}
	s.writeJSON(w, http.StatusOK, dto)
}

func (s *Server) handleRetryJob(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_UUID", "invalid job id")
		return
	}
	dto, err := s.service.RetryJob(r.Context(), id)
	if err != nil {
		if errors.Is(err, jobs.ErrNotFound) {
			s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", "job not found")
			return
		}
		if errors.Is(err, jobs.ErrInvalidTransition) {
			s.writeError(w, r, http.StatusConflict, "INVALID_STATE_TRANSITION", err.Error())
			return
		}
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to retry job")
		return
	}
	s.writeJSON(w, http.StatusAccepted, dto)
}

// --- Batch Endpoints ---

type createBatchRequest struct {
	Name             string          `json:"name,omitempty"`
	Type             string          `json:"type"`
	Priority         flexPriority    `json:"priority,omitempty"`
	RequestedRuntime string          `json:"requested_runtime,omitempty"`
	Payload          json.RawMessage `json:"payload"`
	InputArtifactIDs []string        `json:"input_artifact_ids"`
	RetryPolicy      *retry.Policy   `json:"retry_policy,omitempty"`
	TimeoutSeconds   int32           `json:"timeout_seconds,omitempty"`
	IdempotencyKey   string          `json:"idempotency_key,omitempty"`
}

func (s *Server) handleCreateBatch(w http.ResponseWriter, r *http.Request) {
	if allowed, retryAfter := s.submitLimiter.Allow(); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		s.writeError(w, r, http.StatusTooManyRequests, "SUBMIT_RATE_LIMITED", "Batch submission rate limit exceeded")
		return
	}
	if _, err := s.service.CheckBacklogCapacity(r.Context(), s.cfg.MaxPendingJobs); errors.Is(err, jobs.ErrBackpressure) {
		w.Header().Set("Retry-After", "5")
		s.writeError(w, r, http.StatusTooManyRequests, "QUEUE_BACKLOG_FULL", "Active queue backlog reached limit")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	var req createBatchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", fmt.Sprintf("malformed JSON body: %v", err))
		return
	}

	artIDs := make([]uuid.UUID, 0, len(req.InputArtifactIDs))
	for _, raw := range req.InputArtifactIDs {
		parsed, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil {
			s.writeError(w, r, http.StatusBadRequest, "INVALID_ARTIFACT_ID", fmt.Sprintf("invalid artifact UUID %q", raw))
			return
		}
		artIDs = append(artIDs, parsed)
	}

	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idemKey == "" {
		idemKey = strings.TrimSpace(req.IdempotencyKey)
	}

	p, ok := s.enforceTenantPermission(w, r, auth.PermJobsWrite)
	if !ok {
		return
	}

	batchDTO, replayed, err := s.service.CreateBatch(r.Context(), jobs.CreateBatchInput{
		Name:             req.Name,
		Type:             strings.TrimSpace(req.Type),
		Priority:         req.Priority.Value,
		PrioritySet:      req.Priority.Set,
		RequestedRuntime: req.RequestedRuntime,
		Payload:          req.Payload,
		InputArtifactIDs: artIDs,
		RetryPolicy:      req.RetryPolicy,
		TimeoutSeconds:   req.TimeoutSeconds,
		IdempotencyKey:   idemKey,
	})
	if err != nil {
		var vErr *handlers.ValidationError
		if errors.As(err, &vErr) {
			s.writeError(w, r, http.StatusUnprocessableEntity, vErr.Code, vErr.Message)
			return
		}
		s.logger.Error("create batch failed", "error", err)
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to create batch")
		return
	}
	if p != nil && p.ProjectID != uuid.Nil && s.pool != nil {
		s.tagResourceProject(r.Context(), "batches", batchDTO.ID, p.ProjectID)
		_, _ = s.pool.Exec(r.Context(), `UPDATE jobs SET project_id = $2 WHERE batch_id = $1`, batchDTO.ID, p.ProjectID)
	}
	if replayed {
		w.Header().Set("Idempotency-Replayed", "true")
		s.writeJSON(w, http.StatusOK, batchDTO)
		return
	}
	s.writeJSON(w, http.StatusAccepted, batchDTO)
}

func (s *Server) handleListBatches(w http.ResponseWriter, r *http.Request) {
	p, ok := s.enforceTenantPermission(w, r, auth.PermJobsRead)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if p != nil && p.ProjectID != uuid.Nil && s.pool != nil {
		if limit <= 0 || limit > 100 {
			limit = 20
		}
		if offset < 0 {
			offset = 0
		}
		var total int64
		_ = s.pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM batches WHERE project_id = $1`, p.ProjectID).Scan(&total)
		rows, err := s.pool.Query(r.Context(), `SELECT id FROM batches WHERE project_id = $1 ORDER BY created_at DESC LIMIT $2 OFFSET $3`, p.ProjectID, limit, offset)
		if err != nil {
			s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list project batches")
			return
		}
		items := make([]jobs.BatchDTO, 0)
		for rows.Next() {
			var bid uuid.UUID
			if rows.Scan(&bid) == nil {
				if dto, gErr := s.service.GetBatch(r.Context(), bid); gErr == nil {
					items = append(items, dto)
				}
			}
		}
		rows.Close()
		s.writeJSON(w, http.StatusOK, map[string]any{
			"items":  items,
			"total":  total,
			"limit":  limit,
			"offset": offset,
		})
		return
	}
	items, total, err := s.service.ListBatches(r.Context(), limit, offset)
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list batches")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"items":  items,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

func (s *Server) handleGetBatch(w http.ResponseWriter, r *http.Request) {
	p, ok := s.enforceTenantPermission(w, r, auth.PermJobsRead)
	if !ok {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_UUID", "invalid batch id")
		return
	}
	if p != nil && p.ProjectID != uuid.Nil && !s.verifyResourceProject(r.Context(), "batches", id, p.ProjectID) {
		s.writeError(w, r, http.StatusForbidden, "FORBIDDEN", "batch does not belong to active project")
		return
	}
	dto, err := s.service.GetBatch(r.Context(), id)
	if err != nil {
		if errors.Is(err, jobs.ErrNotFound) {
			s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", "batch not found")
			return
		}
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load batch")
		return
	}
	s.writeJSON(w, http.StatusOK, dto)
}

func (s *Server) handleCancelBatch(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_UUID", "invalid batch id")
		return
	}
	dto, count, err := s.service.CancelBatch(r.Context(), id)
	if err != nil {
		if errors.Is(err, jobs.ErrNotFound) {
			s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", "batch not found")
			return
		}
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to cancel batch")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"batch":          dto,
		"cancelled_jobs": count,
	})
}

func (s *Server) handleRetryBatchFailed(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_UUID", "invalid batch id")
		return
	}
	dto, count, err := s.service.RetryBatchFailed(r.Context(), id)
	if err != nil {
		if errors.Is(err, jobs.ErrNotFound) {
			s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", "batch not found")
			return
		}
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to retry failed batch items")
		return
	}
	s.writeJSON(w, http.StatusAccepted, map[string]any{
		"batch":        dto,
		"retried_jobs": count,
	})
}

func (s *Server) handleDownloadBatchZip(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_UUID", "invalid batch id")
		return
	}
	if _, err := s.service.GetBatch(r.Context(), id); err != nil {
		if errors.Is(err, jobs.ErrNotFound) {
			s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", "batch not found")
			return
		}
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load batch")
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="eventforge-batch-%s.zip"`, id.String()[:8]))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)

	if _, err := s.service.StreamBatchOutputsZip(r.Context(), id, w); err != nil {
		s.logger.Warn("stream batch zip finished with error", "batch_id", id, "error", err)
	}
}

// --- Dead-Letter Endpoints ---

func (s *Server) handleListDeadLetters(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))

	var since *time.Time
	if rawSince := strings.TrimSpace(q.Get("since")); rawSince != "" {
		if parsed, err := time.Parse(time.RFC3339, rawSince); err == nil {
			since = &parsed
		}
	}

	items, total, err := s.service.ListDeadLetters(r.Context(), jobs.ListDeadLettersFilter{
		FailureClass:   strings.TrimSpace(q.Get("failure_class")),
		JobType:        strings.TrimSpace(q.Get("job_type")),
		OnlyUnreplayed: q.Get("only_unreplayed") == "true",
		Since:          since,
		Limit:          limit,
		Offset:         offset,
	})
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list dead letters")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"items":  items,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

func (s *Server) handleReplayDeadLetter(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_UUID", "invalid dead-letter id")
		return
	}
	replayed, err := s.service.ReplayDeadLetter(r.Context(), id)
	if err != nil {
		if errors.Is(err, jobs.ErrNotFound) {
			s.writeError(w, r, http.StatusNotFound, "NOT_FOUND", "dead-letter record not found")
			return
		}
		if errors.Is(err, jobs.ErrArtifactExpired) {
			s.writeError(w, r, http.StatusGone, "ARTIFACT_EXPIRED", err.Error())
			return
		}
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", fmt.Sprintf("replay failed: %v", err))
		return
	}
	s.writeJSON(w, http.StatusAccepted, replayed)
}

func (s *Server) handleReplayDeadLetterBatch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, "INVALID_JSON", "malformed JSON body")
		return
	}
	type replayResult struct {
		DeadLetterID string       `json:"dead_letter_id"`
		Job          *jobs.JobDTO `json:"job,omitempty"`
		Error        string       `json:"error,omitempty"`
	}
	results := make([]replayResult, 0, len(req.IDs))
	for _, raw := range req.IDs {
		id, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil {
			results = append(results, replayResult{DeadLetterID: raw, Error: "invalid UUID"})
			continue
		}
		j, err := s.service.ReplayDeadLetter(r.Context(), id)
		if err != nil {
			results = append(results, replayResult{DeadLetterID: raw, Error: err.Error()})
			continue
		}
		results = append(results, replayResult{DeadLetterID: raw, Job: &j})
	}
	s.writeJSON(w, http.StatusAccepted, map[string]any{"results": results})
}

func (s *Server) handleListWorkers(w http.ResponseWriter, r *http.Request) {
	workers, err := s.service.ListWorkers(r.Context())
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list workers")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": workers})
}

func (s *Server) handleGetQueues(w http.ResponseWriter, r *http.Request) {
	all := queue.InspectAllQueues(r.Context(), s.cfg.RabbitMgmt, s.cfg.RabbitMQURL, s.cfg.RabbitQueueName)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"items": all,
	})
}

func (s *Server) handleGetStatistics(w http.ResponseWriter, r *http.Request) {
	p := principalFromCtx(r.Context())
	scope := "global"
	if p != nil && p.ProjectID != uuid.Nil {
		scope = p.ProjectID.String()
	}
	key := cache.ProjectKey(scope, "statistics")
	if s.cacheStore != nil && s.cacheStore.Enabled() {
		var cached map[string]any
		if hit, err := s.cacheStore.GetJSON(r.Context(), key, &cached); err == nil && hit {
			observability.DefaultMetrics().CacheHitsTotal.Inc()
			w.Header().Set("X-Cache", "HIT")
			s.writeJSON(w, http.StatusOK, cached)
			return
		}
		observability.DefaultMetrics().CacheMissesTotal.Inc()
	}

	var stats jobs.StatisticsDTO
	var err error
	if p != nil && p.ProjectID != uuid.Nil && s.pool != nil {
		stats, err = s.service.GetStatistics(r.Context())
		if err == nil {
			var total, pending, queued, running, retrying, succeeded, failed, dlq, cancelled int64
			var avgExec, avgWait float64
			_ = s.pool.QueryRow(r.Context(), `
				SELECT
					COUNT(*),
					COUNT(*) FILTER (WHERE status = 'pending'),
					COUNT(*) FILTER (WHERE status = 'queued'),
					COUNT(*) FILTER (WHERE status = 'running'),
					COUNT(*) FILTER (WHERE status = 'retry_wait'),
					COUNT(*) FILTER (WHERE status = 'succeeded'),
					COUNT(*) FILTER (WHERE status = 'failed'),
					COUNT(*) FILTER (WHERE status = 'dead_lettered'),
					COUNT(*) FILTER (WHERE status = 'cancelled'),
					COALESCE(AVG(EXTRACT(EPOCH FROM (completed_at - started_at)) * 1000) FILTER (WHERE started_at IS NOT NULL AND completed_at IS NOT NULL), 0),
					COALESCE(AVG(EXTRACT(EPOCH FROM (started_at - created_at)) * 1000) FILTER (WHERE started_at IS NOT NULL), 0)
				FROM jobs
				WHERE project_id = $1
			`, p.ProjectID).Scan(&total, &pending, &queued, &running, &retrying, &succeeded, &failed, &dlq, &cancelled, &avgExec, &avgWait)
			stats.TotalJobs = total
			stats.PendingJobs = pending
			stats.QueuedJobs = queued
			stats.RunningJobs = running
			stats.RetryingJobs = retrying
			stats.SucceededJobs = succeeded
			stats.FailedJobs = failed
			stats.DeadLetteredJobs = dlq
			stats.CancelledJobs = cancelled
			stats.ActiveBacklog = pending + queued + retrying
			stats.AvgExecMs = avgExec
			stats.AvgQueueWaitMs = avgWait
		}
	} else {
		stats, err = s.service.GetStatistics(r.Context())
	}
	if err != nil {
		s.writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to fetch statistics")
		return
	}
	if s.cacheStore != nil && s.cacheStore.Enabled() {
		_ = s.cacheStore.SetJSON(r.Context(), key, stats, s.cfg.CacheTTL)
		w.Header().Set("X-Cache", "MISS")
	}
	s.writeJSON(w, http.StatusOK, stats)
}

// handleEventStream streams Server-Sent Events with Last-Event-ID recovery and
// out-of-order BIGSERIAL commit protection (using a seen-seq set + replay lookback window).
func (s *Server) handleEventStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		s.writeError(w, r, http.StatusInternalServerError, "STREAMING_UNSUPPORTED", "streaming unsupported by response writer")
		return
	}

	var filterJobID *uuid.UUID
	if rawJobID := strings.TrimSpace(r.URL.Query().Get("job_id")); rawJobID != "" {
		parsed, err := uuid.Parse(rawJobID)
		if err != nil {
			s.writeError(w, r, http.StatusBadRequest, "INVALID_UUID", "invalid job_id query parameter")
			return
		}
		filterJobID = &parsed
	}

	var lastSeq int64
	lastIDHeader := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if lastIDHeader == "" {
		lastIDHeader = strings.TrimSpace(r.URL.Query().Get("last_event_id"))
	}
	if lastIDHeader != "" {
		if parsed, err := strconv.ParseInt(lastIDHeader, 10, 64); err == nil && parsed >= 0 {
			lastSeq = parsed
		}
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	// Subscribe BEFORE replaying so no live event is missed between replay and live stream.
	ch, unsub := s.hub.Subscribe()
	defer unsub()

	// Bounded FIFO ring buffer (4096 entries) evicts only the oldest seq instead of wiping all keys.
	const maxSeen = 4096
	seen := make(map[int64]struct{}, 256)
	seenRing := make([]int64, 0, maxSeen)
	ringIdx := 0

	sendEvent := func(ev events.EventDTO) {
		if _, dup := seen[ev.Seq]; dup {
			return
		}
		if filterJobID != nil && ev.JobID != *filterJobID {
			return
		}
		payload, err := json.Marshal(ev)
		if err != nil {
			return
		}
		if len(seenRing) < maxSeen {
			seenRing = append(seenRing, ev.Seq)
		} else {
			delete(seen, seenRing[ringIdx])
			seenRing[ringIdx] = ev.Seq
			ringIdx = (ringIdx + 1) % maxSeen
		}
		seen[ev.Seq] = struct{}{}
		_, _ = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.Seq, ev.EventType, payload)
		flusher.Flush()
	}

	latestSeq, _ := s.hub.LatestSeq(r.Context())
	_, _ = fmt.Fprintf(w, "retry: 2000\nevent: stream.sync\ndata: {\"latest_seq\":%d,\"lookback_window\":256}\n\n", latestSeq)
	flusher.Flush()

	if lastSeq > 0 {
		// 256-seq lookback catches out-of-order concurrent commits; clients also reconcile
		// authoritative PostgreSQL state on stream.sync for gaps larger than 256.
		replayFrom := max(int64(0), lastSeq-256)
		missed, err := s.hub.ReplayAfter(r.Context(), replayFrom, 500)
		if err == nil {
			for _, ev := range missed {
				sendEvent(ev)
			}
		}
	}

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			_, _ = fmt.Fprintf(w, ": heartbeat %d\n\n", time.Now().UTC().Unix())
			flusher.Flush()
		case ev, ok := <-ch:
			if !ok {
				return
			}
			sendEvent(ev)
		}
	}
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(s.cfg.CORSAllowedOrigins))
	for _, o := range s.cfg.CORSAllowedOrigins {
		allowed[o] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			if _, ok := allowed[origin]; ok {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Key, X-CSRF-Token, X-Project-ID, Idempotency-Key, Last-Event-ID, X-Request-ID")
				w.Header().Set("Access-Control-Expose-Headers", "Idempotency-Replayed, Retry-After, X-Request-ID")
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		if r.URL.Path == "/healthz" {
			return
		}
		s.logger.Info("http request",
			"request_id", middleware.GetReqID(r.Context()),
			"method", r.Method,
			"path", r.URL.Path,
			"status", ww.Status(),
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}
