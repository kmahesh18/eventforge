package jobs

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kmahesh18/eventforge/backend/internal/database"
	"github.com/kmahesh18/eventforge/backend/internal/database/sqlcgen"
	"github.com/kmahesh18/eventforge/backend/internal/handlers"
	"github.com/kmahesh18/eventforge/backend/internal/queue"
	"github.com/kmahesh18/eventforge/backend/internal/retry"
)

// BatchProgressDTO holds authoritative counts derived directly from child jobs.
type BatchProgressDTO struct {
	Total           int64   `json:"total"`
	Pending         int64   `json:"pending"`
	Queued          int64   `json:"queued"`
	Waiting         int64   `json:"waiting"`
	Running         int64   `json:"running"`
	Retrying        int64   `json:"retrying"`
	Succeeded       int64   `json:"succeeded"`
	Failed          int64   `json:"failed"`
	DeadLettered    int64   `json:"dead_lettered"`
	Cancelled       int64   `json:"cancelled"`
	Completed       int64   `json:"completed"`
	PercentComplete float64 `json:"percent_complete"`
}

// BatchDTO represents a persisted batch with live aggregated progress and optional child jobs.
type BatchDTO struct {
	ID             uuid.UUID        `json:"id"`
	Name           string           `json:"name"`
	Type           string           `json:"type"`
	Priority         int32            `json:"priority"`
	PriorityLabel    string           `json:"priority_label"`
	RequestedRuntime string           `json:"requested_runtime"`
	Payload          json.RawMessage  `json:"payload"`
	Status           string           `json:"status"`
	TotalJobs        int32            `json:"total_jobs"`
	IdempotencyKey   *string          `json:"idempotency_key,omitempty"`
	Progress         BatchProgressDTO `json:"progress"`
	CreatedAt        time.Time        `json:"created_at"`
	CompletedAt      *time.Time       `json:"completed_at,omitempty"`
	UpdatedAt        time.Time        `json:"updated_at"`
	Jobs             []JobDTO         `json:"jobs,omitempty"`
}

// CreateBatchInput configures a multi-file batch submission.
type CreateBatchInput struct {
	Name             string
	Type             string
	Priority         int32
	PrioritySet      bool
	RequestedRuntime string
	Payload          json.RawMessage
	InputArtifactIDs []uuid.UUID
	RetryPolicy      *retry.Policy
	TimeoutSeconds   int32
	IdempotencyKey   string
}

// DeadLetterDTO represents an authoritative PostgreSQL dead-letter entry.
type DeadLetterDTO struct {
	ID              uuid.UUID       `json:"id"`
	JobID           uuid.UUID       `json:"job_id"`
	JobType         string          `json:"job_type"`
	FailureClass    string          `json:"failure_class"`
	ErrorCode       *string         `json:"error_code,omitempty"`
	ErrorMessage    *string         `json:"error_message,omitempty"`
	AttemptCount    int32           `json:"attempt_count"`
	Payload         json.RawMessage `json:"payload"`
	InputArtifactID *uuid.UUID      `json:"input_artifact_id,omitempty"`
	ReplayedJobID   *uuid.UUID      `json:"replayed_job_id,omitempty"`
	ReplayedAt      *time.Time      `json:"replayed_at,omitempty"`
	DeadLetteredAt  time.Time       `json:"dead_lettered_at"`
}

// ListDeadLettersFilter filters dead-letter records.
type ListDeadLettersFilter struct {
	FailureClass   string
	JobType        string
	OnlyUnreplayed bool
	Since          *time.Time
	Limit          int
	Offset         int
}

// CreateBatch atomically persists a batch and all of its child jobs + outbox rows in one transaction.
func (s *Service) CreateBatch(ctx context.Context, in CreateBatchInput) (BatchDTO, bool, error) {
	handler, ok := s.registry.Get(in.Type)
	if !ok {
		return BatchDTO{}, false, &handlers.ValidationError{
			Code:    "UNKNOWN_JOB_TYPE",
			Message: fmt.Sprintf("unsupported job type %q", in.Type),
		}
	}
	if len(in.InputArtifactIDs) == 0 {
		return BatchDTO{}, false, &handlers.ValidationError{
			Code:    "EMPTY_BATCH",
			Message: "at least one input artifact is required to create a batch",
		}
	}
	if len(in.InputArtifactIDs) > s.maxBatchFiles {
		return BatchDTO{}, false, &handlers.ValidationError{
			Code:    "BATCH_TOO_LARGE",
			Message: fmt.Sprintf("batch exceeds maximum limit of %d files", s.maxBatchFiles),
		}
	}

	if in.IdempotencyKey != "" {
		existing, err := s.q.GetBatchByIdempotencyKey(ctx, database.TextFromString(in.IdempotencyKey))
		if err == nil {
			dto, err := s.GetBatch(ctx, existing.ID)
			return dto, true, err
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return BatchDTO{}, false, err
		}
	}

	rawPayload := in.Payload
	if len(rawPayload) == 0 {
		rawPayload = json.RawMessage(`{}`)
	}

	// Validate every artifact exists before opening the write transaction.
	artifacts := make([]sqlcgen.Artifact, 0, len(in.InputArtifactIDs))
	for _, artID := range in.InputArtifactIDs {
		art, err := s.q.GetArtifact(ctx, artID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return BatchDTO{}, false, &handlers.ValidationError{
					Code:    "ARTIFACT_NOT_FOUND",
					Message: fmt.Sprintf("input artifact %s does not exist", artID),
				}
			}
			return BatchDTO{}, false, err
		}
		if err := handler.Validate(rawPayload, &handlers.ArtifactInfo{
			ID:               art.ID.String(),
			OriginalFilename: art.OriginalFilename,
			ContentType:      art.ContentType,
			ByteSize:         art.ByteSize,
			StorageKey:       art.StorageKey,
		}); err != nil {
			return BatchDTO{}, false, err
		}
		artifacts = append(artifacts, art)
	}

	priority := PriorityNormal
	if in.PrioritySet {
		priority = ClampPriority(in.Priority)
	}
	pol := retry.DefaultPolicy()
	if in.RetryPolicy != nil {
		pol = in.RetryPolicy.Normalize()
	}
	policyBytes, _ := json.Marshal(pol)
	timeoutSec := in.TimeoutSeconds
	if timeoutSec <= 0 {
		timeoutSec = int32(s.defaultTimeout)
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = fmt.Sprintf("%s (%d files)", in.Type, len(artifacts))
	}

	reqRuntime := strings.TrimSpace(strings.ToLower(in.RequestedRuntime))
	if reqRuntime == "" {
		reqRuntime = "auto"
	}
	effectiveRuntime, err := handlers.ResolveEffectiveRuntime(in.Type, reqRuntime)
	if err != nil {
		return BatchDTO{}, false, err
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return BatchDTO{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := s.q.WithTx(tx)
	batchID := uuid.New()

	batchRow, err := qtx.CreateBatch(ctx, sqlcgen.CreateBatchParams{
		ID:               batchID,
		Name:             name,
		Type:             in.Type,
		Priority:         priority,
		Payload:          rawPayload,
		TotalJobs:        int32(len(artifacts)),
		IdempotencyKey:   database.TextFromString(in.IdempotencyKey),
		RequestedRuntime: reqRuntime,
	})
	if err != nil {
		return BatchDTO{}, false, fmt.Errorf("insert batch: %w", err)
	}

	routingKey := queue.RoutingKeyForRuntimeAndPriority(effectiveRuntime, priority)
	createdJobs := make([]JobDTO, 0, len(artifacts))

	for _, art := range artifacts {
		jobID := uuid.New()
		artID := art.ID
		reqHash, _ := ComputeRequestHash(in.Type, artID.String(), rawPayload)

		jRow, err := qtx.CreateJob(ctx, sqlcgen.CreateJobParams{
			ID:               jobID,
			Type:             in.Type,
			Priority:         priority,
			Payload:          rawPayload,
			InputArtifactID:  database.UUIDFromPtr(&artID),
			MaxAttempts:      int32(pol.MaxAttempts),
			RequestHash:      database.TextFromString(reqHash),
			BatchID:          database.UUIDFromPtr(&batchID),
			RetryPolicy:      policyBytes,
			TimeoutSeconds:   timeoutSec,
			RequestedRuntime: reqRuntime,
		})
		if err != nil {
			return BatchDTO{}, false, fmt.Errorf("insert batch job: %w", err)
		}

		evData, _ := json.Marshal(map[string]any{
			"batch_id":          batchID.String(),
			"type":              in.Type,
			"priority":          PriorityLabel(priority),
			"requested_runtime": reqRuntime,
		})
		if _, err := qtx.InsertJobEvent(ctx, sqlcgen.InsertJobEventParams{
			JobID:     jobID,
			EventType: "job.created",
			Status:    string(StatusPending),
			Message:   fmt.Sprintf("Batch job %s queued (%s, runtime=%s)", art.OriginalFilename, PriorityLabel(priority), reqRuntime),
			Data:      evData,
		}); err != nil {
			return BatchDTO{}, false, err
		}

		wireMsg, _ := json.Marshal(queue.JobMessage{
			SchemaVersion:     2,
			JobID:             jobID.String(),
			JobType:           in.Type,
			Priority:          priority,
			RequestedRuntime:  reqRuntime,
			AttemptGeneration: jRow.AttemptGeneration,
			EnqueuedAt:        time.Now().UTC(),
		})
		if _, err := qtx.InsertOutboxEvent(ctx, sqlcgen.InsertOutboxEventParams{
			JobID:      jobID,
			EventType:  "job.dispatch",
			RoutingKey: routingKey,
			Payload:    wireMsg,
		}); err != nil {
			return BatchDTO{}, false, err
		}

		dto := jobToDTO(jRow)
		artDTO := artifactToDTO(art)
		dto.InputArtifact = &artDTO
		createdJobs = append(createdJobs, dto)
	}

	if err := tx.Commit(ctx); err != nil {
		return BatchDTO{}, false, err
	}

	dto := s.buildBatchDTO(ctx, batchRow, createdJobs)
	return dto, false, nil
}

func (s *Service) GetBatch(ctx context.Context, id uuid.UUID) (BatchDTO, error) {
	row, err := s.q.GetBatch(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return BatchDTO{}, ErrNotFound
		}
		return BatchDTO{}, err
	}
	jobRows, err := s.q.ListBatchJobs(ctx, database.UUIDFromPtr(&id))
	if err != nil {
		return BatchDTO{}, err
	}
	jobDTOs := make([]JobDTO, 0, len(jobRows))
	for _, j := range jobRows {
		jobDTOs = append(jobDTOs, s.enrichJobDTO(ctx, j, false))
	}
	return s.buildBatchDTO(ctx, row, jobDTOs), nil
}

func (s *Service) ListBatches(ctx context.Context, limit, offset int) ([]BatchDTO, int64, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	total, err := s.q.CountBatches(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.q.ListBatches(ctx, sqlcgen.ListBatchesParams{
		Limit:  int32(limit),
		Offset: int32(offset),
	})
	if err != nil {
		return nil, 0, err
	}
	out := make([]BatchDTO, 0, len(rows))
	for _, b := range rows {
		out = append(out, s.buildBatchDTO(ctx, b, nil))
	}
	return out, total, nil
}

// CancelBatch cancels all non-terminal jobs remaining in the batch.
func (s *Service) CancelBatch(ctx context.Context, batchID uuid.UUID) (BatchDTO, int, error) {
	if _, err := s.q.GetBatch(ctx, batchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return BatchDTO{}, 0, ErrNotFound
		}
		return BatchDTO{}, 0, err
	}
	jobRows, err := s.q.ListBatchJobs(ctx, database.UUIDFromPtr(&batchID))
	if err != nil {
		return BatchDTO{}, 0, err
	}
	cancelled := 0
	for _, j := range jobRows {
		if CanTransition(Status(j.Status), StatusCancelled) {
			if _, err := s.CancelJob(ctx, j.ID); err == nil {
				cancelled++
			}
		}
	}
	dto, err := s.GetBatch(ctx, batchID)
	return dto, cancelled, err
}

// RetryBatchFailed retries ONLY failed or dead_lettered jobs in the batch (never re-runs succeeded jobs).
func (s *Service) RetryBatchFailed(ctx context.Context, batchID uuid.UUID) (BatchDTO, int, error) {
	if _, err := s.q.GetBatch(ctx, batchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return BatchDTO{}, 0, ErrNotFound
		}
		return BatchDTO{}, 0, err
	}
	jobRows, err := s.q.ListBatchJobs(ctx, database.UUIDFromPtr(&batchID))
	if err != nil {
		return BatchDTO{}, 0, err
	}
	retried := 0
	for _, j := range jobRows {
		if j.Status == string(StatusFailed) || j.Status == string(StatusDeadLettered) {
			if _, err := s.RetryJob(ctx, j.ID); err == nil {
				retried++
			}
		}
	}
	dto, err := s.GetBatch(ctx, batchID)
	return dto, retried, err
}

// StreamBatchOutputsZip streams all succeeded output artifacts from a batch directly
// into w as a valid ZIP archive with collision-free filenames and bounded memory.
func (s *Service) StreamBatchOutputsZip(ctx context.Context, batchID uuid.UUID, w io.Writer) (int, error) {
	jobRows, err := s.q.ListBatchJobs(ctx, database.UUIDFromPtr(&batchID))
	if err != nil {
		return 0, err
	}

	zw := zip.NewWriter(w)
	defer zw.Close()

	usedNames := make(map[string]int)
	written := 0

	for _, j := range jobRows {
		if j.Status != string(StatusSucceeded) || !j.OutputArtifactID.Valid {
			continue
		}
		artID := uuid.UUID(j.OutputArtifactID.Bytes)
		art, err := s.q.GetArtifact(ctx, artID)
		if err != nil {
			continue
		}
		rc, err := s.store.Open(ctx, art.StorageKey)
		if err != nil {
			continue
		}

		entryName := handlers.DeduplicateFilename(handlers.SanitizeZipEntryName(art.OriginalFilename), usedNames)
		entryW, err := zw.Create(entryName)
		if err != nil {
			_ = rc.Close()
			return written, err
		}
		_, copyErr := io.Copy(entryW, rc)
		_ = rc.Close()
		if copyErr != nil {
			return written, copyErr
		}
		written++
	}
	return written, zw.Close()
}

func (s *Service) buildBatchDTO(ctx context.Context, b sqlcgen.Batch, childJobs []JobDTO) BatchDTO {
	bID := b.ID
	progRow, _ := s.q.GetBatchProgress(ctx, database.UUIDFromPtr(&bID))

	waiting := progRow.PendingJobs + progRow.QueuedJobs
	failedTotal := progRow.FailedJobs + progRow.DeadLetteredJobs
	completed := progRow.SucceededJobs + failedTotal + progRow.CancelledJobs
	pct := 0.0
	if progRow.TotalJobs > 0 {
		pct = float64(completed) * 100.0 / float64(progRow.TotalJobs)
	}

	// Derive authoritative status from actual child job states.
	derivedStatus := "running"
	if progRow.TotalJobs > 0 && completed == progRow.TotalJobs {
		switch {
		case progRow.SucceededJobs == progRow.TotalJobs:
			derivedStatus = "completed"
		case progRow.CancelledJobs == progRow.TotalJobs:
			derivedStatus = "cancelled"
		case progRow.SucceededJobs > 0:
			derivedStatus = "partial_failure"
		default:
			derivedStatus = "failed"
		}
	} else if waiting == progRow.TotalJobs && progRow.TotalJobs > 0 {
		derivedStatus = "pending"
	}

	if derivedStatus != b.Status {
		_ = s.q.UpdateBatchStatus(ctx, sqlcgen.UpdateBatchStatusParams{
			ID:     b.ID,
			Status: derivedStatus,
		})
	}

	return BatchDTO{
		ID:               b.ID,
		Name:             b.Name,
		Type:             b.Type,
		Priority:         b.Priority,
		PriorityLabel:    PriorityLabel(b.Priority),
		RequestedRuntime: b.RequestedRuntime,
		Payload:          json.RawMessage(b.Payload),
		Status:         derivedStatus,
		TotalJobs:      b.TotalJobs,
		IdempotencyKey: database.TextToPtr(b.IdempotencyKey),
		Progress: BatchProgressDTO{
			Total:           progRow.TotalJobs,
			Pending:         progRow.PendingJobs,
			Queued:          progRow.QueuedJobs,
			Waiting:         waiting,
			Running:         progRow.RunningJobs,
			Retrying:        progRow.RetryingJobs,
			Succeeded:       progRow.SucceededJobs,
			Failed:          progRow.FailedJobs,
			DeadLettered:    progRow.DeadLetteredJobs,
			Cancelled:       progRow.CancelledJobs,
			Completed:       completed,
			PercentComplete: pct,
		},
		CreatedAt:   b.CreatedAt.UTC(),
		CompletedAt: database.TimestamptzToPtr(b.CompletedAt),
		UpdatedAt:   b.UpdatedAt.UTC(),
		Jobs:        childJobs,
	}
}

// ListDeadLetters queries authoritative dead-letter records with filters.
func (s *Service) ListDeadLetters(ctx context.Context, f ListDeadLettersFilter) ([]DeadLetterDTO, int64, error) {
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 25
	}
	if f.Offset < 0 {
		f.Offset = 0
	}

	where := []string{"1=1"}
	args := []any{}
	idx := 1

	if f.FailureClass != "" {
		where = append(where, fmt.Sprintf("failure_class = $%d", idx))
		args = append(args, f.FailureClass)
		idx++
	}
	if f.JobType != "" {
		where = append(where, fmt.Sprintf("job_type = $%d", idx))
		args = append(args, f.JobType)
		idx++
	}
	if f.OnlyUnreplayed {
		where = append(where, "replayed_job_id IS NULL")
	}
	if f.Since != nil {
		where = append(where, fmt.Sprintf("dead_lettered_at >= $%d", idx))
		args = append(args, f.Since.UTC())
		idx++
	}

	whereSQL := strings.Join(where, " AND ")
	var total int64
	if err := s.pool.QueryRow(ctx, "SELECT COUNT(*) FROM dead_letters WHERE "+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	query := fmt.Sprintf(`
		SELECT id, job_id, job_type, failure_class, error_code, error_message,
		       attempt_count, payload, input_artifact_id, replayed_job_id, replayed_at, dead_lettered_at
		FROM dead_letters
		WHERE %s
		ORDER BY dead_lettered_at DESC
		LIMIT $%d OFFSET $%d`, whereSQL, idx, idx+1)
	args = append(args, f.Limit, f.Offset)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]DeadLetterDTO, 0, f.Limit)
	for rows.Next() {
		var d sqlcgen.DeadLetter
		if err := rows.Scan(
			&d.ID, &d.JobID, &d.JobType, &d.FailureClass, &d.ErrorCode, &d.ErrorMessage,
			&d.AttemptCount, &d.Payload, &d.InputArtifactID, &d.ReplayedJobID, &d.ReplayedAt, &d.DeadLetteredAt,
		); err != nil {
			return nil, 0, err
		}
		items = append(items, deadLetterToDTO(d))
	}
	return items, total, rows.Err()
}

// ReplayDeadLetter creates a brand-new job execution with lineage (replayed_from_job_id)
// after verifying the input artifact still exists on disk and in PostgreSQL.
func (s *Service) ReplayDeadLetter(ctx context.Context, dlqID uuid.UUID) (JobDTO, error) {
	dl, err := s.q.GetDeadLetter(ctx, dlqID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return JobDTO{}, ErrNotFound
		}
		return JobDTO{}, err
	}

	var inputArtID *uuid.UUID
	if dl.InputArtifactID.Valid {
		id := uuid.UUID(dl.InputArtifactID.Bytes)
		art, err := s.q.GetArtifact(ctx, id)
		if err != nil {
			return JobDTO{}, ErrArtifactExpired
		}
		if art.ExpiresAt.Valid && art.ExpiresAt.Time.Before(time.Now().UTC()) {
			return JobDTO{}, ErrArtifactExpired
		}
		rc, err := s.store.Open(ctx, art.StorageKey)
		if err != nil {
			return JobDTO{}, ErrArtifactExpired
		}
		_ = rc.Close()
		inputArtID = &id
	}

	origJob, err := s.q.GetJob(ctx, dl.JobID)
	priority := PriorityNormal
	timeoutSec := int32(s.defaultTimeout)
	reqRuntime := "auto"
	var pol *retry.Policy
	if err == nil {
		priority = origJob.Priority
		timeoutSec = origJob.TimeoutSeconds
		if origJob.RequestedRuntime != "" {
			reqRuntime = origJob.RequestedRuntime
		}
		p := retry.ParsePolicy(origJob.RetryPolicy)
		pol = &p
	}

	origJobID := dl.JobID
	newJob, _, err := s.CreateJob(ctx, CreateJobInput{
		Type:              dl.JobType,
		Payload:           json.RawMessage(dl.Payload),
		InputArtifactID:   inputArtID,
		Priority:          priority,
		PrioritySet:       true,
		RequestedRuntime:  reqRuntime,
		RetryPolicy:       pol,
		TimeoutSeconds:    timeoutSec,
		ReplayedFromJobID: &origJobID,
	})
	if err != nil {
		return JobDTO{}, err
	}

	newID := newJob.ID
	_, _ = s.q.MarkDeadLetterReplayed(ctx, sqlcgen.MarkDeadLetterReplayedParams{
		ID:            dl.ID,
		ReplayedJobID: database.UUIDFromPtr(&newID),
	})

	return newJob, nil
}

func deadLetterToDTO(d sqlcgen.DeadLetter) DeadLetterDTO {
	payload := json.RawMessage(d.Payload)
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	return DeadLetterDTO{
		ID:              d.ID,
		JobID:           d.JobID,
		JobType:         d.JobType,
		FailureClass:    d.FailureClass,
		ErrorCode:       database.TextToPtr(d.ErrorCode),
		ErrorMessage:    database.TextToPtr(d.ErrorMessage),
		AttemptCount:    d.AttemptCount,
		Payload:         payload,
		InputArtifactID: database.UUIDToPtr(d.InputArtifactID),
		ReplayedJobID:   database.UUIDToPtr(d.ReplayedJobID),
		ReplayedAt:      database.TimestamptzToPtr(d.ReplayedAt),
		DeadLetteredAt:  d.DeadLetteredAt.UTC(),
	}
}
