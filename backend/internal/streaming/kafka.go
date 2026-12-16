package streaming

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/kmahesh18/eventforge/backend/internal/observability"
)

const (
	SchemaVersion = 1

	GroupExecutionAnalytics = "eventforge-execution-analytics"
	GroupProjectUsage       = "eventforge-project-usage"
)

// EventEnvelope is the versioned, secret-free Kafka analytics event schema.
type EventEnvelope struct {
	EventID       string         `json:"event_id"`
	EventType     string         `json:"event_type"`
	SchemaVersion int            `json:"schema_version"`
	Timestamp     time.Time      `json:"timestamp"`
	ProjectID     string         `json:"project_id,omitempty"`
	ResourceID    string         `json:"resource_id"`
	JobType       string         `json:"job_type,omitempty"`
	Runtime       string         `json:"runtime,omitempty"`
	Metrics       map[string]any `json:"metrics,omitempty"`
	TraceID       string         `json:"trace_id,omitempty"`
}

// Validate checks required schema fields and rejects malformed events.
func (e EventEnvelope) Validate() error {
	if _, err := uuid.Parse(e.EventID); err != nil {
		return fmt.Errorf("invalid event_id: %w", err)
	}
	if e.EventType == "" {
		return errors.New("event_type is required")
	}
	if e.SchemaVersion < 1 {
		return errors.New("schema_version must be >= 1")
	}
	if e.ResourceID == "" {
		return errors.New("resource_id is required")
	}
	return nil
}

// EnqueueEvent durably records an analytics event into kafka_outbox_events.
// Because it writes to PostgreSQL instead of Kafka directly, Kafka downtime
// NEVER blocks job submission or execution.
func EnqueueEvent(ctx context.Context, pool *pgxpool.Pool, topic string, env EventEnvelope) error {
	if pool == nil {
		return nil
	}
	if topic == "" {
		topic = "eventforge.events"
	}
	if env.EventID == "" {
		env.EventID = uuid.New().String()
	}
	if env.SchemaVersion == 0 {
		env.SchemaVersion = SchemaVersion
	}
	if env.Timestamp.IsZero() {
		env.Timestamp = time.Now().UTC()
	}
	if err := env.Validate(); err != nil {
		return err
	}

	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}

	partKey := env.ResourceID
	if env.ProjectID != "" {
		partKey = env.ProjectID
	}

	var projUUID *uuid.UUID
	if env.ProjectID != "" {
		if parsed, parseErr := uuid.Parse(env.ProjectID); parseErr == nil {
			projUUID = &parsed
		}
	}

	_, err = pool.Exec(ctx, `
		INSERT INTO kafka_outbox_events (
			event_id, topic, partition_key, event_type, schema_version,
			project_id, resource_id, payload, trace_id
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, ''))
		ON CONFLICT (event_id) DO NOTHING
	`, env.EventID, topic, partKey, env.EventType, env.SchemaVersion, projUUID, env.ResourceID, raw, env.TraceID)
	return err
}

// Service manages Kafka publishing (relay) and independent consumer groups.
type Service struct {
	pool    *pgxpool.Pool
	brokers []string
	topic   string
	logger  *slog.Logger
	client  *kgo.Client
}

// NewService constructs a Kafka streaming service. Returns nil if brokers is empty.
func NewService(pool *pgxpool.Pool, brokers []string, topic string, logger *slog.Logger) (*Service, error) {
	if len(brokers) == 0 {
		return nil, nil
	}
	if topic == "" {
		topic = "eventforge.events"
	}
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.AllowAutoTopicCreation(),
		kgo.ProducerBatchCompression(kgo.NoCompression()),
	)
	if err != nil {
		return nil, fmt.Errorf("create kafka client: %w", err)
	}
	return &Service{
		pool:    pool,
		brokers: brokers,
		topic:   topic,
		logger:  logger,
		client:  cl,
	}, nil
}

func (s *Service) Close() {
	if s != nil && s.client != nil {
		s.client.Close()
	}
}

func (s *Service) Ping(ctx context.Context) error {
	if s == nil || s.client == nil {
		return errors.New("kafka disabled")
	}
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return s.client.Ping(cctx)
}

// RelayOnce publishes up to batchSize pending kafka_outbox_events rows to Kafka.
func (s *Service) RelayOnce(ctx context.Context, batchSize int) (int, error) {
	if s == nil || s.client == nil {
		return 0, nil
	}
	if batchSize <= 0 {
		batchSize = 50
	}

	// Update pending metric
	var pending int64
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM kafka_outbox_events WHERE published_at IS NULL`).Scan(&pending); err == nil {
		observability.DefaultMetrics().KafkaOutboxPending.Set(float64(pending))
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	rows, err := tx.Query(ctx, `
		SELECT id, event_id::text, topic, partition_key, payload, COALESCE(trace_id, '')
		FROM kafka_outbox_events
		WHERE published_at IS NULL
		ORDER BY id ASC
		LIMIT $1
		FOR UPDATE SKIP LOCKED
	`, batchSize)
	if err != nil {
		return 0, err
	}

	type pendingRow struct {
		id           int64
		eventID      string
		topic        string
		partitionKey string
		payload      []byte
		traceID      string
	}
	var batch []pendingRow
	for rows.Next() {
		var r pendingRow
		if err := rows.Scan(&r.id, &r.eventID, &r.topic, &r.partitionKey, &r.payload, &r.traceID); err != nil {
			rows.Close()
			return 0, err
		}
		batch = append(batch, r)
	}
	rows.Close()

	if len(batch) == 0 {
		return 0, nil
	}

	published := 0
	for _, r := range batch {
		rec := &kgo.Record{
			Topic: r.topic,
			Key:   []byte(r.partitionKey),
			Value: r.payload,
			Headers: []kgo.RecordHeader{
				{Key: "event_id", Value: []byte(r.eventID)},
				{Key: "trace_id", Value: []byte(r.traceID)},
			},
		}
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		res := s.client.ProduceSync(pctx, rec)
		cancel()
		if err := res.FirstErr(); err != nil {
			_, _ = tx.Exec(ctx, `
				UPDATE kafka_outbox_events
				SET attempt_count = attempt_count + 1, last_error = $2
				WHERE id = $1
			`, r.id, err.Error())
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE kafka_outbox_events SET published_at = NOW(), last_error = NULL WHERE id = $1`, r.id); err != nil {
			return published, err
		}
		published++
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return published, nil
}

// ApplyExecutionAnalytics idempotently persists an event into execution_analytics.
func ApplyExecutionAnalytics(ctx context.Context, pool *pgxpool.Pool, group string, env EventEnvelope, topic string, partition int32, offset int64) (bool, error) {
	if err := env.Validate(); err != nil {
		return false, err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, `
		INSERT INTO kafka_processed_events (consumer_group, event_id, topic, partition_id, event_offset)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (consumer_group, event_id) DO NOTHING
	`, group, env.EventID, topic, partition, offset)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		return false, tx.Commit(ctx) // duplicate delivery safely skipped
	}

	var projUUID *uuid.UUID
	if env.ProjectID != "" {
		if parsed, pErr := uuid.Parse(env.ProjectID); pErr == nil {
			projUUID = &parsed
		}
	}
	durationMs := int64FromMap(env.Metrics, "duration_ms")
	queueWaitMs := int64FromMap(env.Metrics, "queue_wait_ms")
	runtimeName := env.Runtime
	if runtimeName == "" {
		runtimeName = "unknown"
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO execution_analytics (
			event_id, project_id, job_id, job_type, event_type, runtime, duration_ms, queue_wait_ms, trace_id, occurred_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, ''), $10)
		ON CONFLICT (event_id) DO NOTHING
	`, env.EventID, projUUID, env.ResourceID, env.JobType, env.EventType, runtimeName, durationMs, queueWaitMs, env.TraceID, env.Timestamp)
	if err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// ApplyProjectUsage idempotently updates project_usage_daily for a single event.
func ApplyProjectUsage(ctx context.Context, pool *pgxpool.Pool, group string, env EventEnvelope, topic string, partition int32, offset int64) (bool, error) {
	if err := env.Validate(); err != nil {
		return false, err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, `
		INSERT INTO kafka_processed_events (consumer_group, event_id, topic, partition_id, event_offset)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (consumer_group, event_id) DO NOTHING
	`, group, env.EventID, topic, partition, offset)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		return false, tx.Commit(ctx)
	}

	scope := env.ProjectID
	if scope == "" {
		scope = "global"
	}
	runtimeName := env.Runtime
	if runtimeName == "" {
		runtimeName = "unknown"
	}
	dateStr := env.Timestamp.UTC().Format("2006-01-02")

	var sub, succ, fail, ret int64
	switch env.EventType {
	case "job.submitted":
		sub = 1
	case "job.succeeded":
		succ = 1
	case "job.failed", "job.dead_lettered":
		fail = 1
	case "job.retried":
		ret = 1
	}
	execMs := int64FromMap(env.Metrics, "duration_ms")

	_, err = tx.Exec(ctx, `
		INSERT INTO project_usage_daily (
			usage_date, project_scope, runtime, jobs_submitted, jobs_succeeded, jobs_failed, jobs_retried, total_exec_ms, updated_at
		) VALUES ($1::date, $2, $3, $4, $5, $6, $7, $8, NOW())
		ON CONFLICT (usage_date, project_scope, runtime) DO UPDATE SET
			jobs_submitted = project_usage_daily.jobs_submitted + EXCLUDED.jobs_submitted,
			jobs_succeeded = project_usage_daily.jobs_succeeded + EXCLUDED.jobs_succeeded,
			jobs_failed    = project_usage_daily.jobs_failed + EXCLUDED.jobs_failed,
			jobs_retried   = project_usage_daily.jobs_retried + EXCLUDED.jobs_retried,
			total_exec_ms  = project_usage_daily.total_exec_ms + EXCLUDED.total_exec_ms,
			updated_at     = NOW()
	`, dateStr, scope, runtimeName, sub, succ, fail, ret, execMs)
	if err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// RunConsumerGroup consumes records from the Kafka topic for an independent consumer group.
func (s *Service) RunConsumerGroup(ctx context.Context, group string, fromStart bool, handler func(context.Context, EventEnvelope, string, int32, int64) (bool, error)) error {
	if s == nil {
		return nil
	}
	offset := kgo.NewOffset().AtCommitted()
	if fromStart {
		offset = kgo.NewOffset().AtStart()
	}
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(s.brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(s.topic),
		kgo.ConsumeResetOffset(offset),
		kgo.DisableAutoCommit(),
	)
	if err != nil {
		return fmt.Errorf("create consumer group %s: %w", group, err)
	}
	defer cl.Close()

	for {
		fetches := cl.PollFetches(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errs := fetches.Errors(); len(errs) > 0 {
			for _, fe := range errs {
				s.logger.Warn("kafka fetch warning", "group", group, "topic", fe.Topic, "error", fe.Err)
			}
			time.Sleep(500 * time.Millisecond)
			continue
		}

		var processed int64
		fetches.EachRecord(func(rec *kgo.Record) {
			var env EventEnvelope
			if err := json.Unmarshal(rec.Value, &env); err != nil {
				s.logger.Warn("skipping malformed kafka event", "group", group, "offset", rec.Offset, "error", err)
				return
			}
			if _, err := handler(ctx, env, rec.Topic, rec.Partition, rec.Offset); err != nil {
				s.logger.Warn("kafka event processing failed", "group", group, "event_id", env.EventID, "error", err)
				return
			}
			processed++
		})

		if processed > 0 {
			if err := cl.CommitUncommittedOffsets(ctx); err != nil {
				s.logger.Warn("kafka offset commit failed", "group", group, "error", err)
			}
			observability.DefaultMetrics().KafkaConsumerLag.WithLabelValues(group).Set(0)
		}
	}
}

func int64FromMap(m map[string]any, key string) int64 {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	default:
		return 0
	}
}
