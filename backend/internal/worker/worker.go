package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kmahesh18/eventforge/backend/internal/database"
	"github.com/kmahesh18/eventforge/backend/internal/database/sqlcgen"
	"github.com/kmahesh18/eventforge/backend/internal/handlers"
	"github.com/kmahesh18/eventforge/backend/internal/jobs"
	"github.com/kmahesh18/eventforge/backend/internal/queue"
	"github.com/kmahesh18/eventforge/backend/internal/retry"
	"github.com/kmahesh18/eventforge/backend/internal/storage"
)

// Config configures a Worker instance.
type Config struct {
	WorkerID          string
	Concurrency       int
	LeaseDuration     time.Duration
	HeartbeatInterval time.Duration
	ReaperInterval    time.Duration
	MaxUploadBytes    int64
	RetentionHours    int
	Clock             retry.Clock
	Rand              retry.Rand
}

// Worker consumes job messages, claims lease ownership in PostgreSQL,
// runs registered handlers with bounded concurrency and per-job deadlines,
// schedules durable exponential-backoff retries, dead-letters exhausted jobs,
// and reaps abandoned leases.
type Worker struct {
	cfg      Config
	pool     *pgxpool.Pool
	q        *sqlcgen.Queries
	consumer queue.Consumer
	store    storage.Store
	registry *handlers.Registry
	logger   *slog.Logger

	activeJobs atomic.Int32
	wg         sync.WaitGroup
}

func NewWorker(
	cfg Config,
	pool *pgxpool.Pool,
	consumer queue.Consumer,
	store storage.Store,
	registry *handlers.Registry,
	logger *slog.Logger,
) *Worker {
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 4
	}
	if cfg.LeaseDuration <= 0 {
		cfg.LeaseDuration = 60 * time.Second
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = 5 * time.Second
	}
	if cfg.ReaperInterval <= 0 {
		cfg.ReaperInterval = 10 * time.Second
	}
	if cfg.Clock == nil {
		cfg.Clock = retry.RealClock{}
	}
	if cfg.Rand == nil {
		cfg.Rand = retry.RealRand{}
	}
	return &Worker{
		cfg:      cfg,
		pool:     pool,
		q:        sqlcgen.New(pool),
		consumer: consumer,
		store:    store,
		registry: registry,
		logger:   logger.With("worker_id", cfg.WorkerID),
	}
}

// Run registers the worker, starts heartbeat & abandoned-lease reaper loops,
// consumes messages with bounded concurrency, and drains in-flight jobs on shutdown.
func (w *Worker) Run(ctx context.Context) error {
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "localhost"
	}

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	if _, err := w.q.UpsertWorker(ctx, sqlcgen.UpsertWorkerParams{
		ID:             w.cfg.WorkerID,
		Hostname:       hostname,
		Runtime:        "go",
		Version:        "0.3.0",
		Concurrency:    int32(w.cfg.Concurrency),
		SupportedTypes: w.registry.Types(),
		CurrentJobs:    0,
		MemoryRssBytes: int64(ms.Sys),
		CpuPercent:     0,
	}); err != nil {
		return fmt.Errorf("register worker: %w", err)
	}

	w.logger.Info("worker registered and starting",
		"runtime", "go",
		"concurrency", w.cfg.Concurrency,
		"supported_types", w.registry.Types(),
		"lease_duration", w.cfg.LeaseDuration.String(),
	)

	bgCtx, cancelBg := context.WithCancel(context.Background())
	defer cancelBg()

	go w.heartbeatLoop(bgCtx, ctx)
	go w.reaperLoop(ctx)

	sem := make(chan struct{}, w.cfg.Concurrency)

	consumeErr := w.consumer.Consume(ctx, func(_ context.Context, d queue.Delivery) {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			_ = d.Nack(true)
			return
		}

		w.wg.Add(1)
		w.activeJobs.Add(1)
		go func() {
			defer func() {
				w.activeJobs.Add(-1)
				<-sem
				w.wg.Done()
			}()
			w.handleDelivery(ctx, d)
		}()
	})

	w.logger.Info("worker draining in-flight jobs", "in_flight", w.activeJobs.Load())
	w.wg.Wait()
	cancelBg()

	offCtx, cancelOff := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelOff()
	if err := w.q.MarkWorkerOffline(offCtx, w.cfg.WorkerID); err != nil {
		w.logger.Warn("failed to mark worker offline", "error", err)
	}

	if errors.Is(consumeErr, context.Canceled) {
		return nil
	}
	return consumeErr
}

func (w *Worker) heartbeatLoop(bgCtx context.Context, runCtx context.Context) {
	ticker := time.NewTicker(w.cfg.HeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-bgCtx.Done():
			return
		case <-ticker.C:
			status := "online"
			if runCtx.Err() != nil {
				status = "draining"
			}
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			hbCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			err := w.q.HeartbeatWorker(hbCtx, sqlcgen.HeartbeatWorkerParams{
				ID:             w.cfg.WorkerID,
				CurrentJobs:    w.activeJobs.Load(),
				Status:         status,
				MemoryRssBytes: int64(ms.Sys),
				CpuPercent:     0,
			})
			cancel()
			if err != nil {
				w.logger.Warn("worker heartbeat failed", "error", err)
			}
		}
	}
}

func (w *Worker) reaperLoop(ctx context.Context) {
	ticker := time.NewTicker(w.cfg.ReaperInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			reapCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			reclaimed, err := w.ReapExpiredLeases(reapCtx)
			cancel()
			if err != nil && ctx.Err() == nil {
				w.logger.Warn("abandoned lease reaper error", "error", err)
			} else if reclaimed > 0 {
				w.logger.Info("reclaimed expired job leases", "count", reclaimed)
			}
		}
	}
}

// ReapExpiredLeases recovers jobs whose worker crashed or stalled past lease_expires_at.
func (w *Worker) ReapExpiredLeases(ctx context.Context) (int, error) {
	tx, err := w.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := w.q.WithTx(tx)
	expired, err := qtx.FindExpiredRunningJobs(ctx, 20)
	if err != nil {
		return 0, err
	}
	if len(expired) == 0 {
		return 0, nil
	}

	count := 0
	for _, j := range expired {
		if !j.LeaseToken.Valid {
			continue
		}
		leaseID := uuid.UUID(j.LeaseToken.Bytes)

		_ = qtx.FinishJobAttempt(ctx, sqlcgen.FinishJobAttemptParams{
			JobID:        j.ID,
			LeaseToken:   leaseID,
			Status:       "abandoned",
			ErrorCode:    pgText("LEASE_EXPIRED"),
			ErrorMessage: pgText("Worker lease expired before completion"),
		})

		if j.AttemptCount < j.MaxAttempts {
			reclaimedJob, err := qtx.ReclaimExpiredJob(ctx, sqlcgen.ReclaimExpiredJobParams{
				ID:         j.ID,
				LeaseToken: j.LeaseToken,
			})
			if err != nil {
				continue
			}
			effRt, _ := handlers.ResolveEffectiveRuntime(j.Type, j.RequestedRuntime)
			wireMsg, _ := json.Marshal(queue.JobMessage{
				SchemaVersion:     2,
				JobID:             j.ID.String(),
				JobType:           j.Type,
				Priority:          j.Priority,
				RequestedRuntime:  j.RequestedRuntime,
				AttemptGeneration: reclaimedJob.AttemptGeneration,
				EnqueuedAt:        time.Now().UTC(),
			})
			_, _ = qtx.InsertOutboxEvent(ctx, sqlcgen.InsertOutboxEventParams{
				JobID:      j.ID,
				EventType:  "job.dispatch",
				RoutingKey: queue.RoutingKeyForRuntimeAndPriority(effRt, j.Priority),
				Payload:    wireMsg,
			})
			_, _ = qtx.InsertJobEvent(ctx, sqlcgen.InsertJobEventParams{
				JobID:     j.ID,
				EventType: "job.reclaimed",
				Status:    string(jobs.StatusPending),
				WorkerID:  pgText(w.cfg.WorkerID),
				Message:   fmt.Sprintf("Abandoned lease reclaimed (attempt %d/%d, gen %d); re-enqueued", j.AttemptCount, j.MaxAttempts, reclaimedJob.AttemptGeneration),
				Data:      []byte(`{"failure_class":"worker_loss"}`),
			})
		} else {
			if _, err := qtx.DeadLetterExpiredJob(ctx, sqlcgen.DeadLetterExpiredJobParams{
				ID:         j.ID,
				LeaseToken: j.LeaseToken,
			}); err != nil {
				continue
			}
			w.recordDeadLetterTx(ctx, qtx, j, string(retry.ClassWorkerLoss), "LEASE_EXPIRED_MAX_ATTEMPTS", "Worker lease expired after reaching maximum attempts")
		}
		count++
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return count, nil
}

func (w *Worker) handleDelivery(parentCtx context.Context, d queue.Delivery) {
	// Worker capability check: if this worker doesn't support the job type, requeue for a capable peer.
	if d.Message.JobType != "" {
		if _, ok := w.registry.Get(d.Message.JobType); !ok {
			w.logger.Info("job type not supported by this worker; requeuing for capable worker", "job_type", d.Message.JobType, "job_id", d.Message.JobID)
			time.Sleep(150 * time.Millisecond)
			_ = d.Nack(true)
			return
		}
	}

	jobID, err := uuid.Parse(d.Message.JobID)
	if err != nil {
		w.logger.Error("invalid job_id in delivery; nacking to DLX", "job_id", d.Message.JobID)
		_ = d.Nack(false)
		return
	}

	dbCtx := context.Background()
	leaseToken := uuid.New()

	claimedJob, claimed, err := w.claimJob(dbCtx, jobID, leaseToken, d.Message.AttemptGeneration)
	if err != nil {
		w.logger.Error("database error claiming job; nacking with requeue", "job_id", jobID, "error", err)
		_ = d.Nack(true)
		return
	}
	if !claimed {
		// Duplicate delivery, stale attempt_generation, or already claimed/terminal: safe idempotent ack.
		w.logger.Info("skipping duplicate, stale-generation, or already-claimed delivery",
			"job_id", jobID,
			"msg_gen", d.Message.AttemptGeneration,
			"redelivered", d.Redelivered,
		)
		_ = d.Ack()
		return
	}

	w.logger.Info("claimed job",
		"job_id", jobID,
		"type", claimedJob.Type,
		"priority", jobs.PriorityLabel(claimedJob.Priority),
		"attempt", claimedJob.AttemptCount,
	)

	// Per-job execution deadline + lease-loss cancellation context.
	timeout := time.Duration(claimedJob.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	execCtx, cancelTimeout := context.WithTimeout(parentCtx, timeout)
	defer cancelTimeout()
	execCtx, cancelExec := context.WithCancel(execCtx)
	defer cancelExec()

	leaseDone := make(chan struct{})
	go func() {
		defer close(leaseDone)
		w.renewLeaseLoop(execCtx, cancelExec, jobID, leaseToken)
	}()

	out, savedKey, execErr := w.executeJob(execCtx, claimedJob)
	cancelExec()
	<-leaseDone

	if err := w.finalizeJob(dbCtx, claimedJob, leaseToken, out, savedKey, execErr); err != nil {
		w.logger.Error("failed to finalize job state; nacking with requeue", "job_id", jobID, "error", err)
		_ = d.Nack(true)
		return
	}

	// Acknowledge RabbitMQ delivery ONLY after durable PostgreSQL state transition commits.
	if err := d.Ack(); err != nil {
		w.logger.Warn("failed to ack rabbitmq delivery after durable finalization", "job_id", jobID, "error", err)
	}
}

func (w *Worker) claimJob(ctx context.Context, jobID, leaseToken uuid.UUID, expectedGen int32) (sqlcgen.Job, bool, error) {
	tx, err := w.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return sqlcgen.Job{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := w.q.WithTx(tx)
	claimed, err := qtx.ClaimJob(ctx, sqlcgen.ClaimJobParams{
		ID:              jobID,
		AssignedWorker:  pgText(w.cfg.WorkerID),
		LeaseToken:      pgtype.UUID{Bytes: leaseToken, Valid: true},
		Column4:         w.cfg.LeaseDuration.Milliseconds(),
		Column5:         expectedGen,
		ExecutedRuntime: pgText("go"),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlcgen.Job{}, false, nil
		}
		return sqlcgen.Job{}, false, err
	}

	if _, err := qtx.CreateJobAttempt(ctx, sqlcgen.CreateJobAttemptParams{
		JobID:         jobID,
		AttemptNumber: claimed.AttemptCount,
		WorkerID:      pgText(w.cfg.WorkerID),
		LeaseToken:    leaseToken,
	}); err != nil {
		return sqlcgen.Job{}, false, fmt.Errorf("create job attempt: %w", err)
	}

	claimData, _ := json.Marshal(map[string]any{
		"worker_id": w.cfg.WorkerID,
		"attempt":   claimed.AttemptCount,
		"priority":  jobs.PriorityLabel(claimed.Priority),
	})
	if _, err := qtx.InsertJobEvent(ctx, sqlcgen.InsertJobEventParams{
		JobID:     jobID,
		EventType: "job.claimed",
		Status:    string(jobs.StatusRunning),
		WorkerID:  pgText(w.cfg.WorkerID),
		Message:   fmt.Sprintf("Claimed by worker %s (attempt %d/%d)", w.cfg.WorkerID, claimed.AttemptCount, claimed.MaxAttempts),
		Data:      claimData,
	}); err != nil {
		return sqlcgen.Job{}, false, err
	}

	if _, err := qtx.InsertJobEvent(ctx, sqlcgen.InsertJobEventParams{
		JobID:     jobID,
		EventType: "job.started",
		Status:    string(jobs.StatusRunning),
		WorkerID:  pgText(w.cfg.WorkerID),
		Message:   fmt.Sprintf("Processing %s (timeout %ds)", claimed.Type, claimed.TimeoutSeconds),
		Data:      claimData,
	}); err != nil {
		return sqlcgen.Job{}, false, err
	}

	if err := tx.Commit(ctx); err != nil {
		return sqlcgen.Job{}, false, err
	}
	return claimed, true, nil
}

func (w *Worker) renewLeaseLoop(ctx context.Context, cancelExec context.CancelFunc, jobID, leaseToken uuid.UUID) {
	interval := max(w.cfg.LeaseDuration/3, 2*time.Second)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			rCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			affected, err := w.q.RenewJobLease(rCtx, sqlcgen.RenewJobLeaseParams{
				ID:         jobID,
				LeaseToken: pgtype.UUID{Bytes: leaseToken, Valid: true},
				Column3:    w.cfg.LeaseDuration.Milliseconds(),
			})
			cancel()
			if err != nil {
				w.logger.Warn("lease renewal error", "job_id", jobID, "error", err)
				continue
			}
			if affected == 0 {
				w.logger.Warn("lost lease ownership during execution; cancelling handler", "job_id", jobID)
				cancelExec()
				return
			}
		}
	}
}

func (w *Worker) executeJob(ctx context.Context, j sqlcgen.Job) (handlers.ExecutionOutput, string, error) {
	handler, ok := w.registry.Get(j.Type)
	if !ok {
		return handlers.ExecutionOutput{}, "", &handlers.ValidationError{
			Code:    "UNKNOWN_JOB_TYPE",
			Message: fmt.Sprintf("worker does not support job type %q", j.Type),
		}
	}

	var inputInfo *handlers.ArtifactInfo
	if j.InputArtifactID.Valid {
		artID := uuid.UUID(j.InputArtifactID.Bytes)
		art, err := w.q.GetArtifact(ctx, artID)
		if err != nil {
			return handlers.ExecutionOutput{}, "", &retry.PermanentError{
				Code:    "ARTIFACT_NOT_FOUND",
				Message: fmt.Sprintf("load input artifact %s: %v", artID, err),
				Err:     err,
			}
		}
		inputInfo = &handlers.ArtifactInfo{
			ID:               art.ID.String(),
			OriginalFilename: art.OriginalFilename,
			ContentType:      art.ContentType,
			ByteSize:         art.ByteSize,
			StorageKey:       art.StorageKey,
		}
	}

	var lastSavedKey string
	out, err := handler.Execute(ctx, handlers.ExecutionInput{
		JobID:         j.ID.String(),
		AttemptNumber: int(j.AttemptCount),
		Payload:       j.Payload,
		InputArtifact: inputInfo,
		OpenArtifact: func(c context.Context, key string) (io.ReadCloser, error) {
			return w.store.Open(c, key)
		},
		OpenArtifactByID: func(c context.Context, artifactID string) (handlers.ArtifactInfo, io.ReadCloser, error) {
			parsed, err := uuid.Parse(artifactID)
			if err != nil {
				return handlers.ArtifactInfo{}, nil, &handlers.ValidationError{Code: "INVALID_UUID", Message: "invalid artifact id"}
			}
			art, err := w.q.GetArtifact(c, parsed)
			if err != nil {
				return handlers.ArtifactInfo{}, nil, err
			}
			rc, err := w.store.Open(c, art.StorageKey)
			if err != nil {
				return handlers.ArtifactInfo{}, nil, err
			}
			return handlers.ArtifactInfo{
				ID:               art.ID.String(),
				OriginalFilename: art.OriginalFilename,
				ContentType:      art.ContentType,
				ByteSize:         art.ByteSize,
				StorageKey:       art.StorageKey,
			}, rc, nil
		},
		SaveArtifact: func(c context.Context, out handlers.OutputArtifact) (handlers.SavedArtifact, error) {
			putRes, err := w.store.Put(c, out.Reader, w.cfg.MaxUploadBytes)
			if err != nil {
				return handlers.SavedArtifact{}, err
			}
			var expiresAt *time.Time
			if w.cfg.RetentionHours > 0 {
				t := time.Now().UTC().Add(time.Duration(w.cfg.RetentionHours) * time.Hour)
				expiresAt = &t
			}
			artID := uuid.New()
			row, err := w.q.CreateArtifact(c, sqlcgen.CreateArtifactParams{
				ID:               artID,
				OriginalFilename: out.Filename,
				ContentType:      out.ContentType,
				ByteSize:         putRes.ByteSize,
				Sha256:           putRes.SHA256,
				StorageKey:       putRes.StorageKey,
				Kind:             "output",
				Metadata:         []byte(`{}`),
				ExpiresAt:        database.TimestamptzFromPtr(expiresAt),
			})
			if err != nil {
				_ = w.store.Delete(c, putRes.StorageKey)
				return handlers.SavedArtifact{}, err
			}
			lastSavedKey = putRes.StorageKey
			return handlers.SavedArtifact{
				ID:          row.ID.String(),
				Filename:    row.OriginalFilename,
				ContentType: row.ContentType,
				ByteSize:    row.ByteSize,
				SHA256:      row.Sha256,
			}, nil
		},
		EmitProgress: func(msg string, data map[string]any) {
			raw, _ := json.Marshal(data)
			pCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, _ = w.q.InsertJobEvent(pCtx, sqlcgen.InsertJobEventParams{
				JobID:     j.ID,
				EventType: "job.progress",
				Status:    string(jobs.StatusRunning),
				WorkerID:  pgText(w.cfg.WorkerID),
				Message:   msg,
				Data:      raw,
			})
		},
	})
	return out, lastSavedKey, err
}

func (w *Worker) finalizeJob(ctx context.Context, j sqlcgen.Job, leaseToken uuid.UUID, out handlers.ExecutionOutput, savedStorageKey string, execErr error) error {
	tx, err := w.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := w.q.WithTx(tx)
	pgLease := pgtype.UUID{Bytes: leaseToken, Valid: true}

	if execErr == nil {
		resultJSON, _ := json.Marshal(out.Result)
		var outArtID *uuid.UUID
		if out.OutputArtifactID != "" {
			if parsed, err := uuid.Parse(out.OutputArtifactID); err == nil {
				outArtID = &parsed
			}
		}

		_, err := qtx.CompleteJobSuccess(ctx, sqlcgen.CompleteJobSuccessParams{
			ID:               j.ID,
			LeaseToken:       pgLease,
			Result:           resultJSON,
			OutputArtifactID: database.UUIDFromPtr(outArtID),
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				// Fenced out! Immediately clean up any orphaned output artifact produced by this stale worker.
				w.logger.Warn("fenced out while finalizing success; discarding stale result & artifact", "job_id", j.ID)
				w.cleanupStaleArtifact(ctx, outArtID, savedStorageKey)
				return nil
			}
			return err
		}

		_ = qtx.FinishJobAttempt(ctx, sqlcgen.FinishJobAttemptParams{
			JobID:      j.ID,
			LeaseToken: leaseToken,
			Status:     "succeeded",
		})
		_ = qtx.IncrementWorkerCompleted(ctx, w.cfg.WorkerID)

		if _, err := qtx.InsertJobEvent(ctx, sqlcgen.InsertJobEventParams{
			JobID:     j.ID,
			EventType: "job.succeeded",
			Status:    string(jobs.StatusSucceeded),
			WorkerID:  pgText(w.cfg.WorkerID),
			Message:   "Job completed successfully",
			Data:      resultJSON,
		}); err != nil {
			return err
		}

		w.logger.Info("job succeeded", "job_id", j.ID, "type", j.Type)
		return tx.Commit(ctx)
	}

	// Execution failed: classify error and apply retry policy or dead-lettering.
	var vErr *handlers.ValidationError
	isVal := errors.As(execErr, &vErr)
	valCode := ""
	if isVal {
		valCode = vErr.Code
	}
	failureClass, errCode, retryable := retry.ClassifyError(execErr, isVal, valCode)
	pol := retry.ParsePolicy(j.RetryPolicy)
	maxAttempts := int(j.MaxAttempts)
	if maxAttempts <= 0 {
		maxAttempts = pol.MaxAttempts
	}

	// Retryable & within attempt budget -> schedule durable PostgreSQL retry_wait with full jitter.
	if retryable && int(j.AttemptCount) < maxAttempts {
		nextAt, delay := pol.NextRetryAt(int(j.AttemptCount), w.cfg.Clock, w.cfg.Rand)
		_, err := qtx.ScheduleJobRetry(ctx, sqlcgen.ScheduleJobRetryParams{
			ID:           j.ID,
			LeaseToken:   pgLease,
			FailureClass: pgText(string(failureClass)),
			ErrorCode:    pgText(errCode),
			ErrorMessage: pgText(execErr.Error()),
			NextRetryAt:  database.TimestamptzFromPtr(&nextAt),
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				w.logger.Warn("fenced out while scheduling retry; job already transitioned", "job_id", j.ID)
				return nil
			}
			return err
		}

		_ = qtx.FinishJobAttempt(ctx, sqlcgen.FinishJobAttemptParams{
			JobID:        j.ID,
			LeaseToken:   leaseToken,
			Status:       "failed",
			ErrorCode:    pgText(errCode),
			ErrorMessage: pgText(execErr.Error()),
		})
		_ = qtx.IncrementWorkerFailed(ctx, w.cfg.WorkerID)

		evData, _ := json.Marshal(map[string]any{
			"failure_class": string(failureClass),
			"error_code":    errCode,
			"attempt":       j.AttemptCount,
			"max_attempts":  maxAttempts,
			"delay_ms":      delay.Milliseconds(),
			"next_retry_at": nextAt.UTC(),
		})
		if _, err := qtx.InsertJobEvent(ctx, sqlcgen.InsertJobEventParams{
			JobID:     j.ID,
			EventType: "job.retry_scheduled",
			Status:    string(jobs.StatusRetryWait),
			WorkerID:  pgText(w.cfg.WorkerID),
			Message:   fmt.Sprintf("Attempt %d/%d failed (%s); retry scheduled in %dms", j.AttemptCount, maxAttempts, errCode, delay.Milliseconds()),
			Data:      evData,
		}); err != nil {
			return err
		}

		w.logger.Warn("job retry scheduled", "job_id", j.ID, "attempt", j.AttemptCount, "delay_ms", delay.Milliseconds(), "error_code", errCode)
		return tx.Commit(ctx)
	}

	// Cancelled -> do not dead-letter or overwrite if already cancelled.
	if failureClass == retry.ClassCancelled {
		w.logger.Info("job execution cancelled", "job_id", j.ID)
		return nil
	}

	// Exhausted attempts OR permanent/validation failure -> Dead-Letter cleanly!
	_, err = qtx.DeadLetterJob(ctx, sqlcgen.DeadLetterJobParams{
		ID:           j.ID,
		LeaseToken:   pgLease,
		FailureClass: pgText(string(failureClass)),
		ErrorCode:    pgText(errCode),
		ErrorMessage: pgText(execErr.Error()),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			w.logger.Warn("fenced out while dead-lettering job; job already transitioned", "job_id", j.ID)
			return nil
		}
		return err
	}

	_ = qtx.FinishJobAttempt(ctx, sqlcgen.FinishJobAttemptParams{
		JobID:        j.ID,
		LeaseToken:   leaseToken,
		Status:       "failed",
		ErrorCode:    pgText(errCode),
		ErrorMessage: pgText(execErr.Error()),
	})
	_ = qtx.IncrementWorkerFailed(ctx, w.cfg.WorkerID)
	w.recordDeadLetterTx(ctx, qtx, j, string(failureClass), errCode, execErr.Error())

	w.logger.Warn("job dead-lettered", "job_id", j.ID, "failure_class", failureClass, "error_code", errCode)
	return tx.Commit(ctx)
}

func (w *Worker) recordDeadLetterTx(ctx context.Context, qtx *sqlcgen.Queries, j sqlcgen.Job, failureClass, errCode, errMsg string) {
	dlID := uuid.New()
	_, _ = qtx.CreateDeadLetter(ctx, sqlcgen.CreateDeadLetterParams{
		ID:              dlID,
		JobID:           j.ID,
		JobType:         j.Type,
		FailureClass:    failureClass,
		ErrorCode:       pgText(errCode),
		ErrorMessage:    pgText(errMsg),
		AttemptCount:    j.AttemptCount,
		Payload:         j.Payload,
		InputArtifactID: j.InputArtifactID,
	})

	dlPayload, _ := json.Marshal(map[string]any{
		"dead_letter_id": dlID.String(),
		"job_id":         j.ID.String(),
		"job_type":       j.Type,
		"failure_class":  failureClass,
		"error_code":     errCode,
		"error_message":  errMsg,
		"attempt_count":  j.AttemptCount,
		"dead_lettered":  time.Now().UTC(),
	})
	_, _ = qtx.InsertOutboxEvent(ctx, sqlcgen.InsertOutboxEventParams{
		JobID:      j.ID,
		EventType:  "job.dead_letter",
		RoutingKey: queue.RoutingKeyDeadLetter,
		Payload:    dlPayload,
	})

	_, _ = qtx.InsertJobEvent(ctx, sqlcgen.InsertJobEventParams{
		JobID:     j.ID,
		EventType: "job.dead_lettered",
		Status:    string(jobs.StatusDeadLettered),
		WorkerID:  pgText(w.cfg.WorkerID),
		Message:   fmt.Sprintf("Dead-lettered (%s: %s)", failureClass, errMsg),
		Data:      dlPayload,
	})
}

func (w *Worker) cleanupStaleArtifact(ctx context.Context, artID *uuid.UUID, storageKey string) {
	if storageKey != "" {
		_ = w.store.Delete(ctx, storageKey)
	}
	if artID != nil {
		_ = w.q.DeleteArtifact(ctx, *artID)
	}
}

func pgText(s string) pgtype.Text {
	if s == "" {
		return pgtype.Text{Valid: false}
	}
	return pgtype.Text{String: s, Valid: true}
}
