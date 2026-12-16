package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kmahesh18/eventforge/backend/internal/database"
	"github.com/kmahesh18/eventforge/backend/internal/database/sqlcgen"
	"github.com/kmahesh18/eventforge/backend/internal/events"
	"github.com/kmahesh18/eventforge/backend/internal/handlers"
	"github.com/kmahesh18/eventforge/backend/internal/queue"
	"github.com/kmahesh18/eventforge/backend/internal/retry"
	"github.com/kmahesh18/eventforge/backend/internal/storage"
)

var (
	ErrNotFound            = errors.New("resource not found")
	ErrIdempotencyConflict = errors.New("idempotency key already used with different request payload")
	ErrInvalidTransition   = errors.New("invalid job state transition")
	ErrArtifactExpired     = errors.New("input artifact has expired or is no longer available")
	ErrBackpressure        = errors.New("queue backlog capacity exceeded")
)

// ArtifactDTO is the JSON representation of an uploaded or generated artifact.
type ArtifactDTO struct {
	ID               uuid.UUID       `json:"id"`
	OriginalFilename string          `json:"original_filename"`
	ContentType      string          `json:"content_type"`
	ByteSize         int64           `json:"byte_size"`
	SHA256           string          `json:"sha256"`
	Kind             string          `json:"kind"`
	Metadata         json.RawMessage `json:"metadata"`
	DownloadURL      string          `json:"download_url"`
	CreatedAt        time.Time       `json:"created_at"`
	ExpiresAt        *time.Time      `json:"expires_at,omitempty"`
}

// JobAttemptDTO describes an individual execution attempt for a job.
type JobAttemptDTO struct {
	ID            uuid.UUID  `json:"id"`
	JobID         uuid.UUID  `json:"job_id"`
	AttemptNumber int32      `json:"attempt_number"`
	WorkerID      *string    `json:"worker_id,omitempty"`
	Status        string     `json:"status"`
	ErrorCode     *string    `json:"error_code,omitempty"`
	ErrorMessage  *string    `json:"error_message,omitempty"`
	StartedAt     time.Time  `json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
	DurationMs    *int64     `json:"duration_ms,omitempty"`
}

// JobDTO is the canonical JSON representation of a Job returned by the REST API.
type JobDTO struct {
	ID                uuid.UUID       `json:"id"`
	Type              string          `json:"type"`
	Status            string          `json:"status"`
	Priority          int32           `json:"priority"`
	PriorityLabel     string          `json:"priority_label"`
	RequestedRuntime  string          `json:"requested_runtime"`
	ExecutedRuntime   *string         `json:"executed_runtime,omitempty"`
	BatchID           *uuid.UUID      `json:"batch_id,omitempty"`
	Payload           json.RawMessage `json:"payload"`
	Result            json.RawMessage `json:"result,omitempty"`
	InputArtifactID   *uuid.UUID      `json:"input_artifact_id,omitempty"`
	OutputArtifactID  *uuid.UUID      `json:"output_artifact_id,omitempty"`
	AttemptCount      int32           `json:"attempt_count"`
	MaxAttempts       int32           `json:"max_attempts"`
	AttemptGeneration int32           `json:"attempt_generation"`
	RetryPolicy       retry.Policy    `json:"retry_policy"`
	NextRetryAt       *time.Time      `json:"next_retry_at,omitempty"`
	TimeoutSeconds    int32           `json:"timeout_seconds"`
	AssignedWorker    *string         `json:"assigned_worker,omitempty"`
	FailureClass      *string         `json:"failure_class,omitempty"`
	ErrorCode         *string         `json:"error_code,omitempty"`
	ErrorMessage      *string         `json:"error_message,omitempty"`
	DeadLetteredAt    *time.Time      `json:"dead_lettered_at,omitempty"`
	ReplayedFromJobID *uuid.UUID      `json:"replayed_from_job_id,omitempty"`
	IdempotencyKey    *string         `json:"idempotency_key,omitempty"`
	CreatedAt         time.Time       `json:"created_at"`
	QueuedAt          *time.Time      `json:"queued_at,omitempty"`
	StartedAt         *time.Time      `json:"started_at,omitempty"`
	CompletedAt       *time.Time      `json:"completed_at,omitempty"`
	UpdatedAt         time.Time       `json:"updated_at"`
	QueueWaitMs       *int64          `json:"queue_wait_ms,omitempty"`
	ExecutionMs       *int64          `json:"execution_ms,omitempty"`
	InputArtifact     *ArtifactDTO    `json:"input_artifact,omitempty"`
	OutputArtifact    *ArtifactDTO    `json:"output_artifact,omitempty"`
	Attempts          []JobAttemptDTO `json:"attempts,omitempty"`
}

// WorkerDTO represents a registered worker process (Go or Rust).
type WorkerDTO struct {
	ID              string    `json:"id"`
	Hostname        string    `json:"hostname"`
	Runtime         string    `json:"runtime"`
	Version         string    `json:"version"`
	Concurrency     int32     `json:"concurrency"`
	SupportedTypes  []string  `json:"supported_types"`
	Status          string    `json:"status"`
	Online          bool      `json:"online"`
	CurrentJobs     int32     `json:"current_jobs"`
	JobsCompleted   int64     `json:"jobs_completed"`
	JobsFailed      int64     `json:"jobs_failed"`
	MemoryRSSBytes  int64     `json:"memory_rss_bytes"`
	CPUPercent      float64   `json:"cpu_percent"`
	StartedAt       time.Time `json:"started_at"`
	LastHeartbeatAt time.Time `json:"last_heartbeat_at"`
	UptimeSeconds   int64     `json:"uptime_seconds"`
}

// StatisticsDTO holds aggregate platform counts and latency averages.
type StatisticsDTO struct {
	TotalJobs        int64   `json:"total_jobs"`
	PendingJobs      int64   `json:"pending_jobs"`
	QueuedJobs       int64   `json:"queued_jobs"`
	RunningJobs      int64   `json:"running_jobs"`
	RetryingJobs     int64   `json:"retrying_jobs"`
	SucceededJobs    int64   `json:"succeeded_jobs"`
	FailedJobs       int64   `json:"failed_jobs"`
	DeadLetteredJobs int64   `json:"dead_lettered_jobs"`
	CancelledJobs    int64   `json:"cancelled_jobs"`
	PendingOutbox    int64   `json:"pending_outbox"`
	ActiveBacklog    int64   `json:"active_backlog"`
	OnlineWorkers    int     `json:"online_workers"`
	TotalWorkers     int     `json:"total_workers"`
	AvgExecMs        float64 `json:"avg_exec_ms"`
	AvgQueueWaitMs   float64 `json:"avg_queue_wait_ms"`
}

// CreateJobInput holds validated API request parameters for submitting a job.
type CreateJobInput struct {
	Type              string
	Payload           json.RawMessage
	InputArtifactID   *uuid.UUID
	Priority          int32
	PrioritySet       bool
	RequestedRuntime  string
	MaxAttempts       int32
	RetryPolicy       *retry.Policy
	TimeoutSeconds    int32
	IdempotencyKey    string
	BatchID           *uuid.UUID
	ReplayedFromJobID *uuid.UUID
}

// ListJobsFilter configures pagination, filtering, and sorting.
type ListJobsFilter struct {
	Status   string
	Type     string
	Priority *int32
	BatchID  *uuid.UUID
	Search   string
	SortBy   string
	Order    string
	Limit    int
	Offset   int
}

// ListJobsResult is the paginated response returned by ListJobs.
type ListJobsResult struct {
	Items  []JobDTO `json:"items"`
	Total  int64    `json:"total"`
	Limit  int      `json:"limit"`
	Offset int      `json:"offset"`
}

// Service coordinates authoritative PostgreSQL state, outbox writes, batches, DLQ, and artifact storage.
type Service struct {
	pool           *pgxpool.Pool
	q              *sqlcgen.Queries
	store          storage.Store
	registry       *handlers.Registry
	retentionHours int
	defaultTimeout int
	maxBatchFiles  int
	logger         *slog.Logger
}

func NewService(pool *pgxpool.Pool, store storage.Store, registry *handlers.Registry, retentionHours int, logger *slog.Logger) *Service {
	return &Service{
		pool:           pool,
		q:              sqlcgen.New(pool),
		store:          store,
		registry:       registry,
		retentionHours: retentionHours,
		defaultTimeout: 120,
		maxBatchFiles:  100,
		logger:         logger,
	}
}

func (s *Service) SetLimits(defaultTimeoutSec, maxBatchFiles int) {
	if defaultTimeoutSec > 0 {
		s.defaultTimeout = defaultTimeoutSec
	}
	if maxBatchFiles > 0 {
		s.maxBatchFiles = maxBatchFiles
	}
}

// CheckBacklogCapacity enforces bounded queue backpressure.
func (s *Service) CheckBacklogCapacity(ctx context.Context, maxPending int64) (int64, error) {
	if maxPending <= 0 {
		return 0, nil
	}
	count, err := s.q.CountActiveBacklogJobs(ctx)
	if err != nil {
		return 0, err
	}
	if count >= maxPending {
		return count, ErrBackpressure
	}
	return count, nil
}

// UploadArtifact persists a file to ArtifactStore and records its metadata in PostgreSQL.
func (s *Service) UploadArtifact(ctx context.Context, filename, contentType, kind string, r io.Reader, maxBytes int64) (ArtifactDTO, error) {
	if kind == "" {
		kind = "input"
	}
	putRes, err := s.store.Put(ctx, r, maxBytes)
	if err != nil {
		return ArtifactDTO{}, err
	}

	var expiresAt *time.Time
	if s.retentionHours > 0 {
		t := time.Now().UTC().Add(time.Duration(s.retentionHours) * time.Hour)
		expiresAt = &t
	}

	artID := uuid.New()
	row, err := s.q.CreateArtifact(ctx, sqlcgen.CreateArtifactParams{
		ID:               artID,
		OriginalFilename: filename,
		ContentType:      contentType,
		ByteSize:         putRes.ByteSize,
		Sha256:           putRes.SHA256,
		StorageKey:       putRes.StorageKey,
		Kind:             kind,
		Metadata:         []byte(`{}`),
		ExpiresAt:        database.TimestamptzFromPtr(expiresAt),
	})
	if err != nil {
		_ = s.store.Delete(ctx, putRes.StorageKey)
		return ArtifactDTO{}, fmt.Errorf("create artifact row: %w", err)
	}
	return artifactToDTO(row), nil
}

func (s *Service) GetArtifact(ctx context.Context, id uuid.UUID) (ArtifactDTO, string, error) {
	row, err := s.q.GetArtifact(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ArtifactDTO{}, "", ErrNotFound
		}
		return ArtifactDTO{}, "", err
	}
	return artifactToDTO(row), row.StorageKey, nil
}

func (s *Service) OpenArtifact(ctx context.Context, storageKey string) (io.ReadCloser, error) {
	return s.store.Open(ctx, storageKey)
}

// CreateJob atomically validates and inserts the job, initial job_event, and outbox_event.
func (s *Service) CreateJob(ctx context.Context, in CreateJobInput) (JobDTO, bool, error) {
	handler, ok := s.registry.Get(in.Type)
	if !ok {
		return JobDTO{}, false, &handlers.ValidationError{
			Code:    "UNKNOWN_JOB_TYPE",
			Message: fmt.Sprintf("unsupported job type %q", in.Type),
		}
	}

	rawPayload := in.Payload
	if len(rawPayload) == 0 {
		rawPayload = json.RawMessage(`{}`)
	}

	var inputInfo *handlers.ArtifactInfo
	var inputArtDTO *ArtifactDTO
	if in.InputArtifactID != nil {
		row, err := s.q.GetArtifact(ctx, *in.InputArtifactID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return JobDTO{}, false, &handlers.ValidationError{
					Code:    "ARTIFACT_NOT_FOUND",
					Message: fmt.Sprintf("input artifact %s does not exist", in.InputArtifactID.String()),
				}
			}
			return JobDTO{}, false, err
		}
		dto := artifactToDTO(row)
		inputArtDTO = &dto
		inputInfo = &handlers.ArtifactInfo{
			ID:               row.ID.String(),
			OriginalFilename: row.OriginalFilename,
			ContentType:      row.ContentType,
			ByteSize:         row.ByteSize,
			StorageKey:       row.StorageKey,
		}
	}

	if err := handler.Validate(rawPayload, inputInfo); err != nil {
		return JobDTO{}, false, err
	}

	inputIDStr := ""
	if in.InputArtifactID != nil {
		inputIDStr = in.InputArtifactID.String()
	}
	reqHash, err := ComputeRequestHash(in.Type, inputIDStr, rawPayload)
	if err != nil {
		return JobDTO{}, false, &handlers.ValidationError{Code: "INVALID_PAYLOAD", Message: err.Error()}
	}

	if in.IdempotencyKey != "" {
		existing, err := s.q.GetJobByIdempotencyKey(ctx, database.TextFromString(in.IdempotencyKey))
		if err == nil {
			if existing.RequestHash.String != reqHash {
				return JobDTO{}, false, ErrIdempotencyConflict
			}
			return s.enrichJobDTO(ctx, existing, false), true, nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return JobDTO{}, false, err
		}
	}

	priority := PriorityNormal
	if in.PrioritySet {
		priority = ClampPriority(in.Priority)
	}

	pol := retry.DefaultPolicy()
	if in.RetryPolicy != nil {
		pol = in.RetryPolicy.Normalize()
	}
	if in.MaxAttempts > 0 {
		pol.MaxAttempts = int(in.MaxAttempts)
		pol = pol.Normalize()
	}
	policyBytes, _ := json.Marshal(pol)

	timeoutSec := in.TimeoutSeconds
	if timeoutSec <= 0 {
		timeoutSec = int32(s.defaultTimeout)
	}
	if timeoutSec > 3600 {
		timeoutSec = 3600
	}

	reqRuntime := strings.TrimSpace(strings.ToLower(in.RequestedRuntime))
	if reqRuntime == "" {
		reqRuntime = "auto"
	}
	effectiveRuntime, err := handlers.ResolveEffectiveRuntime(in.Type, reqRuntime)
	if err != nil {
		return JobDTO{}, false, err
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return JobDTO{}, false, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := s.q.WithTx(tx)
	jobID := uuid.New()

	createdJob, err := qtx.CreateJob(ctx, sqlcgen.CreateJobParams{
		ID:                jobID,
		Type:              in.Type,
		Priority:          priority,
		Payload:           rawPayload,
		InputArtifactID:   database.UUIDFromPtr(in.InputArtifactID),
		MaxAttempts:       int32(pol.MaxAttempts),
		IdempotencyKey:    database.TextFromString(in.IdempotencyKey),
		RequestHash:       database.TextFromString(reqHash),
		BatchID:           database.UUIDFromPtr(in.BatchID),
		RetryPolicy:       policyBytes,
		TimeoutSeconds:    timeoutSec,
		ReplayedFromJobID: database.UUIDFromPtr(in.ReplayedFromJobID),
		RequestedRuntime:  reqRuntime,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if in.IdempotencyKey != "" && errors.As(err, &pgErr) && pgErr.Code == "23505" {
			existing, lookupErr := s.q.GetJobByIdempotencyKey(ctx, database.TextFromString(in.IdempotencyKey))
			if lookupErr == nil {
				if existing.RequestHash.String != reqHash {
					return JobDTO{}, false, ErrIdempotencyConflict
				}
				return s.enrichJobDTO(ctx, existing, false), true, nil
			}
		}
		return JobDTO{}, false, fmt.Errorf("insert job: %w", err)
	}

	eventData, _ := json.Marshal(map[string]any{
		"type":              createdJob.Type,
		"priority":          PriorityLabel(createdJob.Priority),
		"requested_runtime": reqRuntime,
		"routed_runtime":    effectiveRuntime,
		"input_artifact_id": inputIDStr,
	})
	if _, err := qtx.InsertJobEvent(ctx, sqlcgen.InsertJobEventParams{
		JobID:     createdJob.ID,
		EventType: "job.created",
		Status:    string(StatusPending),
		Message:   fmt.Sprintf("Job %s (%s priority, runtime=%s) submitted and persisted to outbox", createdJob.Type, PriorityLabel(createdJob.Priority), reqRuntime),
		Data:      eventData,
	}); err != nil {
		return JobDTO{}, false, fmt.Errorf("insert job.created event: %w", err)
	}

	routingKey := queue.RoutingKeyForRuntimeAndPriority(effectiveRuntime, createdJob.Priority)
	wireMsg, _ := json.Marshal(queue.JobMessage{
		SchemaVersion:     2,
		JobID:             createdJob.ID.String(),
		JobType:           createdJob.Type,
		Priority:          createdJob.Priority,
		RequestedRuntime:  reqRuntime,
		AttemptGeneration: createdJob.AttemptGeneration,
		EnqueuedAt:        time.Now().UTC(),
	})
	if _, err := qtx.InsertOutboxEvent(ctx, sqlcgen.InsertOutboxEventParams{
		JobID:      createdJob.ID,
		EventType:  "job.dispatch",
		RoutingKey: routingKey,
		Payload:    wireMsg,
	}); err != nil {
		return JobDTO{}, false, fmt.Errorf("insert outbox event: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return JobDTO{}, false, fmt.Errorf("commit create job tx: %w", err)
	}

	dto := jobToDTO(createdJob)
	dto.InputArtifact = inputArtDTO
	return dto, false, nil
}

func (s *Service) GetJob(ctx context.Context, id uuid.UUID) (JobDTO, error) {
	row, err := s.q.GetJob(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return JobDTO{}, ErrNotFound
		}
		return JobDTO{}, err
	}
	return s.enrichJobDTO(ctx, row, true), nil
}

func (s *Service) ListJobs(ctx context.Context, f ListJobsFilter) (ListJobsResult, error) {
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 20
	}
	if f.Offset < 0 {
		f.Offset = 0
	}

	whereClauses := []string{"1=1"}
	args := []any{}
	argIdx := 1

	if f.Status != "" {
		whereClauses = append(whereClauses, fmt.Sprintf("status = $%d", argIdx))
		args = append(args, f.Status)
		argIdx++
	}
	if f.Type != "" {
		whereClauses = append(whereClauses, fmt.Sprintf("type = $%d", argIdx))
		args = append(args, f.Type)
		argIdx++
	}
	if f.Priority != nil {
		whereClauses = append(whereClauses, fmt.Sprintf("priority = $%d", argIdx))
		args = append(args, *f.Priority)
		argIdx++
	}
	if f.BatchID != nil {
		whereClauses = append(whereClauses, fmt.Sprintf("batch_id = $%d", argIdx))
		args = append(args, *f.BatchID)
		argIdx++
	}
	if f.Search != "" {
		pattern := "%" + strings.TrimSpace(f.Search) + "%"
		whereClauses = append(whereClauses, fmt.Sprintf("(id::text ILIKE $%d OR type ILIKE $%d OR COALESCE(assigned_worker, '') ILIKE $%d OR COALESCE(error_message, '') ILIKE $%d)", argIdx, argIdx, argIdx, argIdx))
		args = append(args, pattern)
		argIdx++
	}

	whereSQL := strings.Join(whereClauses, " AND ")

	var total int64
	if err := s.pool.QueryRow(ctx, "SELECT COUNT(*) FROM jobs WHERE "+whereSQL, args...).Scan(&total); err != nil {
		return ListJobsResult{}, fmt.Errorf("count jobs: %w", err)
	}

	sortCol := "created_at"
	switch f.SortBy {
	case "updated_at", "started_at", "completed_at", "status", "type", "priority":
		sortCol = f.SortBy
	}
	sortDir := "DESC"
	if strings.EqualFold(f.Order, "asc") {
		sortDir = "ASC"
	}

	listSQL := fmt.Sprintf(`
		SELECT id, type, status, priority, payload, result, input_artifact_id, output_artifact_id,
		       attempt_count, max_attempts, assigned_worker, lease_token, lease_expires_at,
		       error_code, error_message, idempotency_key, request_hash,
		       created_at, queued_at, started_at, completed_at, updated_at,
		       batch_id, next_retry_at, retry_policy, failure_class, dead_lettered_at,
		       replayed_from_job_id, timeout_seconds, attempt_generation,
		       requested_runtime, executed_runtime
		FROM jobs
		WHERE %s
		ORDER BY %s %s, created_at DESC
		LIMIT $%d OFFSET $%d`, whereSQL, sortCol, sortDir, argIdx, argIdx+1)
	args = append(args, f.Limit, f.Offset)

	rows, err := s.pool.Query(ctx, listSQL, args...)
	if err != nil {
		return ListJobsResult{}, fmt.Errorf("query jobs: %w", err)
	}
	defer rows.Close()

	items := make([]JobDTO, 0, f.Limit)
	for rows.Next() {
		var j sqlcgen.Job
		if err := rows.Scan(
			&j.ID, &j.Type, &j.Status, &j.Priority, &j.Payload, &j.Result, &j.InputArtifactID, &j.OutputArtifactID,
			&j.AttemptCount, &j.MaxAttempts, &j.AssignedWorker, &j.LeaseToken, &j.LeaseExpiresAt,
			&j.ErrorCode, &j.ErrorMessage, &j.IdempotencyKey, &j.RequestHash,
			&j.CreatedAt, &j.QueuedAt, &j.StartedAt, &j.CompletedAt, &j.UpdatedAt,
			&j.BatchID, &j.NextRetryAt, &j.RetryPolicy, &j.FailureClass, &j.DeadLetteredAt,
			&j.ReplayedFromJobID, &j.TimeoutSeconds, &j.AttemptGeneration,
			&j.RequestedRuntime, &j.ExecutedRuntime,
		); err != nil {
			return ListJobsResult{}, fmt.Errorf("scan job: %w", err)
		}
		items = append(items, jobToDTO(j))
	}
	if err := rows.Err(); err != nil {
		return ListJobsResult{}, err
	}

	return ListJobsResult{
		Items:  items,
		Total:  total,
		Limit:  f.Limit,
		Offset: f.Offset,
	}, nil
}

// CancelJob cancels a pending, queued, running, or retry_wait job in a race-safe transaction.
func (s *Service) CancelJob(ctx context.Context, id uuid.UUID) (JobDTO, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return JobDTO{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := s.q.WithTx(tx)
	existing, err := qtx.GetJob(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return JobDTO{}, ErrNotFound
		}
		return JobDTO{}, err
	}
	if !CanTransition(Status(existing.Status), StatusCancelled) {
		return JobDTO{}, fmt.Errorf("%w: cannot cancel job in %q state", ErrInvalidTransition, existing.Status)
	}

	cancelled, err := qtx.CancelJob(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return JobDTO{}, fmt.Errorf("%w: job reached terminal state before cancellation", ErrInvalidTransition)
		}
		return JobDTO{}, err
	}

	if existing.LeaseToken.Valid {
		_ = qtx.FinishJobAttempt(ctx, sqlcgen.FinishJobAttemptParams{
			JobID:        id,
			LeaseToken:   uuid.UUID(existing.LeaseToken.Bytes),
			Status:       "cancelled",
			ErrorCode:    database.TextFromString("JOB_CANCELLED"),
			ErrorMessage: database.TextFromString("Cancelled by user request"),
		})
	}

	if _, err := qtx.InsertJobEvent(ctx, sqlcgen.InsertJobEventParams{
		JobID:     id,
		EventType: "job.cancelled",
		Status:    string(StatusCancelled),
		Message:   "Job cancelled by user request",
		Data:      []byte(`{}`),
	}); err != nil {
		return JobDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return JobDTO{}, err
	}
	return s.enrichJobDTO(ctx, cancelled, true), nil
}

// RetryJob transitions a failed, cancelled, or dead_lettered job back to pending with a new attempt_generation.
func (s *Service) RetryJob(ctx context.Context, id uuid.UUID) (JobDTO, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return JobDTO{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := s.q.WithTx(tx)
	existing, err := qtx.GetJob(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return JobDTO{}, ErrNotFound
		}
		return JobDTO{}, err
	}
	if !CanTransition(Status(existing.Status), StatusPending) {
		return JobDTO{}, fmt.Errorf("%w: only failed, cancelled, or dead_lettered jobs can be retried (current: %q)", ErrInvalidTransition, existing.Status)
	}

	retried, err := qtx.RequeueJobForRetry(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return JobDTO{}, fmt.Errorf("%w: job cannot be retried", ErrInvalidTransition)
		}
		return JobDTO{}, err
	}

	if _, err := qtx.InsertJobEvent(ctx, sqlcgen.InsertJobEventParams{
		JobID:     id,
		EventType: "job.retried",
		Status:    string(StatusPending),
		Message:   fmt.Sprintf("Job manually retried (generation %d) and re-added to outbox", retried.AttemptGeneration),
		Data:      []byte(`{}`),
	}); err != nil {
		return JobDTO{}, err
	}

	effRt, _ := handlers.ResolveEffectiveRuntime(retried.Type, retried.RequestedRuntime)
	wireMsg, _ := json.Marshal(queue.JobMessage{
		SchemaVersion:     2,
		JobID:             retried.ID.String(),
		JobType:           retried.Type,
		Priority:          retried.Priority,
		RequestedRuntime:  retried.RequestedRuntime,
		AttemptGeneration: retried.AttemptGeneration,
		EnqueuedAt:        time.Now().UTC(),
	})
	if _, err := qtx.InsertOutboxEvent(ctx, sqlcgen.InsertOutboxEventParams{
		JobID:      retried.ID,
		EventType:  "job.dispatch",
		RoutingKey: queue.RoutingKeyForRuntimeAndPriority(effRt, retried.Priority),
		Payload:    wireMsg,
	}); err != nil {
		return JobDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return JobDTO{}, err
	}
	return s.enrichJobDTO(ctx, retried, true), nil
}

func (s *Service) ListJobEvents(ctx context.Context, jobID uuid.UUID) ([]events.EventDTO, error) {
	if _, err := s.q.GetJob(ctx, jobID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rows, err := s.q.ListJobEvents(ctx, jobID)
	if err != nil {
		return nil, err
	}
	out := make([]events.EventDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, events.FromModel(r))
	}
	return out, nil
}

func (s *Service) ListWorkers(ctx context.Context) ([]WorkerDTO, error) {
	_, _ = s.q.MarkStaleWorkersOffline(ctx)
	rows, err := s.q.ListWorkers(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	out := make([]WorkerDTO, 0, len(rows))
	for _, w := range rows {
		online := w.Status == "online" && now.Sub(w.LastHeartbeatAt.UTC()) < 30*time.Second
		uptime := int64(0)
		if online {
			uptime = int64(now.Sub(w.StartedAt.UTC()).Seconds())
		}
		types := w.SupportedTypes
		if types == nil {
			types = []string{}
		}
		out = append(out, WorkerDTO{
			ID:              w.ID,
			Hostname:        w.Hostname,
			Runtime:         w.Runtime,
			Version:         w.Version,
			Concurrency:     w.Concurrency,
			SupportedTypes:  types,
			Status:          w.Status,
			Online:          online,
			CurrentJobs:     w.CurrentJobs,
			JobsCompleted:   w.JobsCompleted,
			JobsFailed:      w.JobsFailed,
			MemoryRSSBytes:  w.MemoryRssBytes,
			CPUPercent:      w.CpuPercent,
			StartedAt:       w.StartedAt.UTC(),
			LastHeartbeatAt: w.LastHeartbeatAt.UTC(),
			UptimeSeconds:   uptime,
		})
	}
	return out, nil
}

func (s *Service) GetStatistics(ctx context.Context) (StatisticsDTO, error) {
	stats, err := s.q.GetJobStatistics(ctx)
	if err != nil {
		return StatisticsDTO{}, err
	}
	pendingOutbox, err := s.q.CountPendingOutboxEvents(ctx)
	if err != nil {
		return StatisticsDTO{}, err
	}
	workers, err := s.ListWorkers(ctx)
	if err != nil {
		return StatisticsDTO{}, err
	}
	online := 0
	for _, w := range workers {
		if w.Online {
			online++
		}
	}
	return StatisticsDTO{
		TotalJobs:        stats.TotalJobs,
		PendingJobs:      stats.PendingJobs,
		QueuedJobs:       stats.QueuedJobs,
		RunningJobs:      stats.RunningJobs,
		RetryingJobs:     stats.RetryingJobs,
		SucceededJobs:    stats.SucceededJobs,
		FailedJobs:       stats.FailedJobs,
		DeadLetteredJobs: stats.DeadLetteredJobs,
		CancelledJobs:    stats.CancelledJobs,
		PendingOutbox:    pendingOutbox,
		ActiveBacklog:    stats.PendingJobs + stats.QueuedJobs + stats.RetryingJobs,
		OnlineWorkers:    online,
		TotalWorkers:     len(workers),
		AvgExecMs:        stats.AvgExecMs,
		AvgQueueWaitMs:   stats.AvgQueueWaitMs,
	}, nil
}

func (s *Service) CleanupExpiredArtifacts(ctx context.Context, limit int32) (int, error) {
	rows, err := s.q.ListExpiredArtifacts(ctx, limit)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, art := range rows {
		if err := s.store.Delete(ctx, art.StorageKey); err != nil {
			s.logger.Warn("failed to delete expired artifact file", "artifact_id", art.ID, "error", err)
			continue
		}
		if err := s.q.DeleteArtifact(ctx, art.ID); err != nil {
			s.logger.Warn("failed to delete expired artifact row", "artifact_id", art.ID, "error", err)
			continue
		}
		removed++
	}
	return removed, nil
}

func (s *Service) enrichJobDTO(ctx context.Context, row sqlcgen.Job, includeAttempts bool) JobDTO {
	dto := jobToDTO(row)
	if dto.InputArtifactID != nil {
		if art, err := s.q.GetArtifact(ctx, *dto.InputArtifactID); err == nil {
			a := artifactToDTO(art)
			dto.InputArtifact = &a
		}
	}
	if dto.OutputArtifactID != nil {
		if art, err := s.q.GetArtifact(ctx, *dto.OutputArtifactID); err == nil {
			a := artifactToDTO(art)
			dto.OutputArtifact = &a
		}
	}
	if includeAttempts {
		if attempts, err := s.q.ListJobAttempts(ctx, row.ID); err == nil {
			dto.Attempts = make([]JobAttemptDTO, 0, len(attempts))
			for _, a := range attempts {
				var dur *int64
				if a.DurationMs.Valid {
					v := a.DurationMs.Int64
					dur = &v
				}
				dto.Attempts = append(dto.Attempts, JobAttemptDTO{
					ID:            a.ID,
					JobID:         a.JobID,
					AttemptNumber: a.AttemptNumber,
					WorkerID:      database.TextToPtr(a.WorkerID),
					Status:        a.Status,
					ErrorCode:     database.TextToPtr(a.ErrorCode),
					ErrorMessage:  database.TextToPtr(a.ErrorMessage),
					StartedAt:     a.StartedAt.UTC(),
					FinishedAt:    database.TimestamptzToPtr(a.FinishedAt),
					DurationMs:    dur,
				})
			}
		}
	}
	return dto
}

func jobToDTO(j sqlcgen.Job) JobDTO {
	payload := json.RawMessage(j.Payload)
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	var result json.RawMessage
	if len(j.Result) > 0 {
		result = json.RawMessage(j.Result)
	}
	startedAt := database.TimestamptzToPtr(j.StartedAt)
	completedAt := database.TimestamptzToPtr(j.CompletedAt)

	var queueWaitMs *int64
	if startedAt != nil {
		ms := startedAt.Sub(j.CreatedAt.UTC()).Milliseconds()
		if ms < 0 {
			ms = 0
		}
		queueWaitMs = &ms
	}
	var execMs *int64
	if startedAt != nil && completedAt != nil {
		ms := completedAt.Sub(*startedAt).Milliseconds()
		if ms < 0 {
			ms = 0
		}
		execMs = &ms
	}

	reqRt := j.RequestedRuntime
	if reqRt == "" {
		reqRt = "auto"
	}

	return JobDTO{
		ID:                j.ID,
		Type:              j.Type,
		Status:            j.Status,
		Priority:          j.Priority,
		PriorityLabel:     PriorityLabel(j.Priority),
		RequestedRuntime:  reqRt,
		ExecutedRuntime:   database.TextToPtr(j.ExecutedRuntime),
		BatchID:           database.UUIDToPtr(j.BatchID),
		Payload:           payload,
		Result:            result,
		InputArtifactID:   database.UUIDToPtr(j.InputArtifactID),
		OutputArtifactID:  database.UUIDToPtr(j.OutputArtifactID),
		AttemptCount:      j.AttemptCount,
		MaxAttempts:       j.MaxAttempts,
		AttemptGeneration: j.AttemptGeneration,
		RetryPolicy:       retry.ParsePolicy(j.RetryPolicy),
		NextRetryAt:       database.TimestamptzToPtr(j.NextRetryAt),
		TimeoutSeconds:    j.TimeoutSeconds,
		AssignedWorker:    database.TextToPtr(j.AssignedWorker),
		FailureClass:      database.TextToPtr(j.FailureClass),
		ErrorCode:         database.TextToPtr(j.ErrorCode),
		ErrorMessage:      database.TextToPtr(j.ErrorMessage),
		DeadLetteredAt:    database.TimestamptzToPtr(j.DeadLetteredAt),
		ReplayedFromJobID: database.UUIDToPtr(j.ReplayedFromJobID),
		IdempotencyKey:    database.TextToPtr(j.IdempotencyKey),
		CreatedAt:         j.CreatedAt.UTC(),
		QueuedAt:          database.TimestamptzToPtr(j.QueuedAt),
		StartedAt:         startedAt,
		CompletedAt:       completedAt,
		UpdatedAt:         j.UpdatedAt.UTC(),
		QueueWaitMs:       queueWaitMs,
		ExecutionMs:       execMs,
	}
}

func artifactToDTO(a sqlcgen.Artifact) ArtifactDTO {
	meta := json.RawMessage(a.Metadata)
	if len(meta) == 0 {
		meta = json.RawMessage(`{}`)
	}
	return ArtifactDTO{
		ID:               a.ID,
		OriginalFilename: a.OriginalFilename,
		ContentType:      a.ContentType,
		ByteSize:         a.ByteSize,
		SHA256:           a.Sha256,
		Kind:             a.Kind,
		Metadata:         meta,
		DownloadURL:      fmt.Sprintf("/api/v1/artifacts/%s/download", a.ID.String()),
		CreatedAt:        a.CreatedAt.UTC(),
		ExpiresAt:        database.TimestamptzToPtr(a.ExpiresAt),
	}
}
