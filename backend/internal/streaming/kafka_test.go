package streaming

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kmahesh18/eventforge/backend/internal/observability"
)

func TestEventEnvelopeValidation(t *testing.T) {
	valid := EventEnvelope{
		EventID:       uuid.New().String(),
		EventType:     "job.succeeded",
		SchemaVersion: 1,
		Timestamp:     time.Now().UTC(),
		ResourceID:    uuid.New().String(),
		JobType:       "image.resize",
		Runtime:       "rust",
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid envelope, got %v", err)
	}

	invalid := valid
	invalid.EventID = "not-a-uuid"
	if err := invalid.Validate(); err == nil {
		t.Fatal("expected invalid event_id to fail validation")
	}
}

func TestKafkaRelayConsumersAndIdempotentReplay(t *testing.T) {
	brokersEnv := strings.TrimSpace(os.Getenv("KAFKA_BROKERS"))
	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if brokersEnv == "" || dbURL == "" {
		t.Skip("KAFKA_BROKERS and DATABASE_URL required for live Kafka integration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()

	logger := observability.NewLogger("kafka-test", "info", "text")
	topic := "eventforge.test." + uuid.New().String()[:8]
	svc, err := NewService(pool, strings.Split(brokersEnv, ","), topic, logger)
	if err != nil {
		t.Fatalf("new kafka service: %v", err)
	}
	defer svc.Close()

	if err := svc.Ping(ctx); err != nil {
		t.Fatalf("kafka ping failed: %v", err)
	}

	eventID := uuid.New().String()
	jobID := uuid.New().String()
	env := EventEnvelope{
		EventID:       eventID,
		EventType:     "job.succeeded",
		SchemaVersion: 1,
		Timestamp:     time.Now().UTC(),
		ResourceID:    jobID,
		JobType:       "image.resize",
		Runtime:       "rust",
		Metrics:       map[string]any{"duration_ms": 42, "queue_wait_ms": 5},
		TraceID:       "0123456789abcdef0123456789abcdef",
	}

	if err := EnqueueEvent(ctx, pool, topic, env); err != nil {
		t.Fatalf("enqueue kafka outbox: %v", err)
	}
	pub, err := svc.RelayOnce(ctx, 20)
	if err != nil || pub < 1 {
		t.Fatalf("relay once failed: pub=%d err=%v", pub, err)
	}

	// Verify idempotent analytics consumer + duplicate rejection
	applied1, err := ApplyExecutionAnalytics(ctx, pool, GroupExecutionAnalytics, env, topic, 0, 0)
	if err != nil || !applied1 {
		t.Fatalf("first apply analytics failed: applied=%v err=%v", applied1, err)
	}
	applied2, err := ApplyExecutionAnalytics(ctx, pool, GroupExecutionAnalytics, env, topic, 0, 0)
	if err != nil || applied2 {
		t.Fatalf("duplicate event must be skipped idempotently: applied=%v err=%v", applied2, err)
	}

	// Verify independent project usage consumer group
	usageApplied, err := ApplyProjectUsage(ctx, pool, GroupProjectUsage, env, topic, 0, 0)
	if err != nil || !usageApplied {
		t.Fatalf("project usage consumer failed: applied=%v err=%v", usageApplied, err)
	}

	// Verify real Kafka consumer group replay from start
	replayCtx, replayCancel := context.WithTimeout(ctx, 8*time.Second)
	defer replayCancel()
	replayGroup := "replay-" + uuid.New().String()[:8]
	replayed := 0
	_ = svc.RunConsumerGroup(replayCtx, replayGroup, true, func(c context.Context, got EventEnvelope, top string, part int32, off int64) (bool, error) {
		if got.EventID == eventID {
			replayed++
			replayCancel()
		}
		return true, nil
	})
	if replayed != 1 {
		t.Fatalf("expected 1 replayed event from Kafka topic %s, got %d", topic, replayed)
	}
}
