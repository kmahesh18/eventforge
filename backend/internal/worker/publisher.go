package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kmahesh18/eventforge/backend/internal/database/sqlcgen"
	"github.com/kmahesh18/eventforge/backend/internal/handlers"
	"github.com/kmahesh18/eventforge/backend/internal/jobs"
	"github.com/kmahesh18/eventforge/backend/internal/queue"
)

// OutboxPublisher relays pending rows from PostgreSQL outbox_events to RabbitMQ
// using publisher confirms and also runs the durable retry scheduler for retry_wait jobs.
type OutboxPublisher struct {
	pool          *pgxpool.Pool
	q             *sqlcgen.Queries
	publisher     queue.Publisher
	pollInterval  time.Duration
	retryInterval time.Duration
	batchSize     int32
	logger        *slog.Logger
}

func NewOutboxPublisher(pool *pgxpool.Pool, publisher queue.Publisher, pollInterval time.Duration, batchSize int32, logger *slog.Logger) *OutboxPublisher {
	if pollInterval <= 0 {
		pollInterval = 150 * time.Millisecond
	}
	if batchSize <= 0 {
		batchSize = 50
	}
	return &OutboxPublisher{
		pool:          pool,
		q:             sqlcgen.New(pool),
		publisher:     publisher,
		pollInterval:  pollInterval,
		retryInterval: 500 * time.Millisecond,
		batchSize:     batchSize,
		logger:        logger,
	}
}

func (p *OutboxPublisher) SetRetryInterval(d time.Duration) {
	if d > 0 {
		p.retryInterval = d
	}
}

// Run polls both the outbox table and the durable retry_wait schedule until ctx is cancelled.
func (p *OutboxPublisher) Run(ctx context.Context) error {
	p.logger.Info("outbox publisher & retry scheduler started",
		"poll_interval", p.pollInterval.String(),
		"retry_interval", p.retryInterval.String(),
		"batch_size", p.batchSize,
	)

	go p.runRetryScheduler(ctx)

	wakeupCh := make(chan struct{}, 1)
	go p.listenOutboxWakeup(ctx, wakeupCh)

	ticker := time.NewTicker(p.pollInterval)
	defer ticker.Stop()

	for {
		processed, err := p.ProcessBatch(ctx)
		if err != nil && ctx.Err() == nil {
			p.logger.Warn("outbox batch error", "error", err)
		}

		if processed >= int(p.batchSize) && ctx.Err() == nil {
			continue
		}

		select {
		case <-ctx.Done():
			p.logger.Info("outbox publisher shutting down")
			return nil
		case <-wakeupCh:
		case <-ticker.C:
		}
	}
}

// listenOutboxWakeup subscribes to PostgreSQL NOTIFY eventforge_outbox_wakeup so
// outbox relays trigger in sub-millisecond time while durable polling stays as fallback.
func (p *OutboxPublisher) listenOutboxWakeup(ctx context.Context, wakeupCh chan<- struct{}) {
	for {
		if ctx.Err() != nil {
			return
		}
		conn, err := p.pool.Acquire(ctx)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
				continue
			}
		}
		if _, err := conn.Exec(ctx, "LISTEN eventforge_outbox_wakeup"); err != nil {
			conn.Release()
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
				continue
			}
		}
		for {
			if _, err := conn.Conn().WaitForNotification(ctx); err != nil {
				conn.Release()
				break
			}
			select {
			case wakeupCh <- struct{}{}:
			default:
			}
		}
	}
}

func (p *OutboxPublisher) runRetryScheduler(ctx context.Context) {
	ticker := time.NewTicker(p.retryInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			promoted, err := p.ProcessDueRetries(ctx)
			if err != nil && ctx.Err() == nil {
				p.logger.Warn("retry scheduler error", "error", err)
			} else if promoted > 0 {
				p.logger.Info("promoted due retry_wait jobs to pending", "count", promoted)
			}
		}
	}
}

// ProcessDueRetries atomically claims due retry_wait jobs via FOR UPDATE SKIP LOCKED,
// promotes them to pending with an incremented attempt_generation, and inserts outbox rows.
// Safe to run concurrently across multiple scheduler instances.
func (p *OutboxPublisher) ProcessDueRetries(ctx context.Context) (int, error) {
	tx, err := p.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, fmt.Errorf("begin retry scheduler tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := p.q.WithTx(tx)
	due, err := qtx.FindDueRetryJobs(ctx, p.batchSize)
	if err != nil {
		return 0, fmt.Errorf("find due retry jobs: %w", err)
	}
	if len(due) == 0 {
		return 0, nil
	}

	promotedCount := 0
	for _, j := range due {
		promoted, err := qtx.PromoteRetryJobToPending(ctx, j.ID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return promotedCount, err
		}

		evData, _ := json.Marshal(map[string]any{
			"attempt_generation": promoted.AttemptGeneration,
			"priority":           jobs.PriorityLabel(promoted.Priority),
		})
		_, _ = qtx.InsertJobEvent(ctx, sqlcgen.InsertJobEventParams{
			JobID:     promoted.ID,
			EventType: "job.retry_ready",
			Status:    string(jobs.StatusPending),
			Message:   fmt.Sprintf("Retry delay elapsed; re-enqueued (generation %d)", promoted.AttemptGeneration),
			Data:      evData,
		})

		effRt, _ := handlers.ResolveEffectiveRuntime(promoted.Type, promoted.RequestedRuntime)
		wireMsg, _ := json.Marshal(queue.JobMessage{
			SchemaVersion:     2,
			JobID:             promoted.ID.String(),
			JobType:           promoted.Type,
			Priority:          promoted.Priority,
			RequestedRuntime:  promoted.RequestedRuntime,
			AttemptGeneration: promoted.AttemptGeneration,
			EnqueuedAt:        time.Now().UTC(),
		})
		if _, err := qtx.InsertOutboxEvent(ctx, sqlcgen.InsertOutboxEventParams{
			JobID:      promoted.ID,
			EventType:  "job.dispatch",
			RoutingKey: queue.RoutingKeyForRuntimeAndPriority(effRt, promoted.Priority),
			Payload:    wireMsg,
		}); err != nil {
			return promotedCount, err
		}

		promotedCount++
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit retry scheduler tx: %w", err)
	}
	return promotedCount, nil
}

// ProcessBatch locks a batch of pending outbox rows via FOR UPDATE SKIP LOCKED,
// publishes each message to RabbitMQ with confirms, marks it published, and
// safely transitions pending -> queued without overwriting running/terminal states.
func (p *OutboxPublisher) ProcessBatch(ctx context.Context) (int, error) {
	tx, err := p.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, fmt.Errorf("begin outbox tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := p.q.WithTx(tx)
	rows, err := qtx.FetchPendingOutboxEvents(ctx, p.batchSize)
	if err != nil {
		return 0, fmt.Errorf("fetch pending outbox events: %w", err)
	}
	if len(rows) == 0 {
		return 0, nil
	}

	publishedCount := 0
	for _, ev := range rows {
		pubCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		var pubErr error

		if ev.EventType == "job.dead_letter" {
			pubErr = p.publisher.PublishDeadLetter(pubCtx, ev.Payload, fmt.Sprintf("dlq-%d", ev.ID))
		} else {
			var msg queue.JobMessage
			body := ev.Payload
			if err := json.Unmarshal(ev.Payload, &msg); err == nil {
				msg.OutboxID = ev.ID
				if enriched, err := json.Marshal(msg); err == nil {
					body = enriched
				}
			}
			pubErr = p.publisher.Publish(pubCtx, ev.RoutingKey, body, fmt.Sprintf("outbox-%d", ev.ID))
		}
		cancel()

		if pubErr != nil {
			_ = qtx.RecordOutboxAttemptError(ctx, sqlcgen.RecordOutboxAttemptErrorParams{
				ID:        ev.ID,
				LastError: pgText(pubErr.Error()),
			})
			p.logger.Warn("failed to publish outbox event to rabbitmq", "outbox_id", ev.ID, "job_id", ev.JobID, "error", pubErr)
			continue
		}

		if err := qtx.MarkOutboxEventPublished(ctx, ev.ID); err != nil {
			return publishedCount, fmt.Errorf("mark outbox published: %w", err)
		}

		if ev.EventType != "job.dead_letter" {
			// Race-safe transition: only pending -> queued.
			if _, err := qtx.MarkJobQueued(ctx, ev.JobID); err == nil {
				data, _ := json.Marshal(map[string]any{"outbox_id": ev.ID, "routing_key": ev.RoutingKey})
				_, _ = qtx.InsertJobEvent(ctx, sqlcgen.InsertJobEventParams{
					JobID:     ev.JobID,
					EventType: "job.queued",
					Status:    string(jobs.StatusQueued),
					Message:   "Published to RabbitMQ with broker confirmation",
					Data:      data,
				})
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return publishedCount, fmt.Errorf("mark job queued: %w", err)
			}
		}

		publishedCount++
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit outbox batch: %w", err)
	}
	return publishedCount, nil
}
