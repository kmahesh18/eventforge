package queue

import (
	"context"
	"fmt"
	"time"
)

const (
	RoutingKeyDispatch         = "jobs.dispatch"
	RoutingKeyDispatchLow      = "jobs.dispatch.low"
	RoutingKeyDispatchNormal   = "jobs.dispatch.normal"
	RoutingKeyDispatchHigh     = "jobs.dispatch.high"
	RoutingKeyDispatchCritical = "jobs.dispatch.critical"
	RoutingKeyDeadLetter       = "jobs.dead_letter"
)

func priorityName(priority int32) string {
	switch priority {
	case 0:
		return "low"
	case 2:
		return "high"
	case 3:
		return "critical"
	default:
		return "normal"
	}
}

// RoutingKeyForPriority maps numeric priority (0..3) to the shared auto AMQP routing key.
func RoutingKeyForPriority(priority int32) string {
	return RoutingKeyForRuntimeAndPriority("auto", priority)
}

// RoutingKeyForRuntimeAndPriority maps (effectiveRuntime, priority) to a deterministic routing key:
//   - "auto" -> "jobs.dispatch.<priority>"       (consumed by both Go and Rust workers)
//   - "go"   -> "jobs.dispatch.go.<priority>"    (consumed only by Go workers)
//   - "rust" -> "jobs.dispatch.rust.<priority>"  (consumed only by Rust workers)
func RoutingKeyForRuntimeAndPriority(effectiveRuntime string, priority int32) string {
	p := priorityName(priority)
	switch effectiveRuntime {
	case "go":
		return fmt.Sprintf("jobs.dispatch.go.%s", p)
	case "rust":
		return fmt.Sprintf("jobs.dispatch.rust.%s", p)
	default:
		return fmt.Sprintf("jobs.dispatch.%s", p)
	}
}

// JobMessage is the language-neutral JSON wire contract published to RabbitMQ.
// Shared between Go and Rust workers (see contracts/job-message/v2.schema.json).
type JobMessage struct {
	SchemaVersion     int       `json:"schema_version"`
	JobID             string    `json:"job_id"`
	JobType           string    `json:"job_type"`
	Priority          int32     `json:"priority"`
	RequestedRuntime  string    `json:"requested_runtime,omitempty"`
	AttemptGeneration int32     `json:"attempt_generation,omitempty"`
	OutboxID          int64     `json:"outbox_id,omitempty"`
	TraceParent       string    `json:"traceparent,omitempty"`
	EnqueuedAt        time.Time `json:"enqueued_at"`
}

// Delivery wraps a single message delivered to a worker with manual ack/nack controls.
type Delivery struct {
	Message     JobMessage
	RawBody     []byte
	QueueName   string
	Redelivered bool
	Ack         func() error
	Nack        func(requeue bool) error
}

// Publisher publishes durable messages to the broker with delivery confirmation.
type Publisher interface {
	Publish(ctx context.Context, routingKey string, body []byte, messageID string) error
	PublishDeadLetter(ctx context.Context, body []byte, messageID string) error
	Ping(ctx context.Context) error
	Close() error
}

// Consumer consumes messages from the broker with manual acknowledgements.
type Consumer interface {
	Consume(ctx context.Context, handler func(ctx context.Context, d Delivery)) error
	Close() error
}

// QueueStats describes live broker queue depth and consumer counts.
type QueueStats struct {
	Name            string `json:"name"`
	Priority        string `json:"priority,omitempty"`
	Runtime         string `json:"runtime,omitempty"`
	MessagesReady   int    `json:"messages_ready"`
	MessagesUnacked int    `json:"messages_unacked"`
	MessagesTotal   int    `json:"messages_total"`
	Consumers       int    `json:"consumers"`
	BrokerReachable bool   `json:"broker_reachable"`
}
