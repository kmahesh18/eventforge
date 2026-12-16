package events

import (
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kmahesh18/eventforge/backend/internal/database"
	"github.com/kmahesh18/eventforge/backend/internal/database/sqlcgen"
)

const pgNotifyChannel = "eventforge_job_events"

// EventDTO is the JSON payload sent over SSE and returned by GET /api/v1/jobs/{id}/events.
type EventDTO struct {
	Seq       int64           `json:"seq"`
	ID        uuid.UUID       `json:"id"`
	JobID     uuid.UUID       `json:"job_id"`
	EventType string          `json:"event_type"`
	Status    string          `json:"status"`
	WorkerID  *string         `json:"worker_id,omitempty"`
	Message   string          `json:"message"`
	Data      json.RawMessage `json:"data"`
	CreatedAt time.Time       `json:"created_at"`
}

func FromModel(m sqlcgen.JobEvent) EventDTO {
	data := json.RawMessage(m.Data)
	if len(data) == 0 {
		data = json.RawMessage(`{}`)
	}
	return EventDTO{
		Seq:       m.Seq,
		ID:        m.ID,
		JobID:     m.JobID,
		EventType: m.EventType,
		Status:    m.Status,
		WorkerID:  database.TextToPtr(m.WorkerID),
		Message:   m.Message,
		Data:      data,
		CreatedAt: m.CreatedAt.UTC(),
	}
}

// Hub listens to PostgreSQL NOTIFY events from job_events inserts and fans them
// out to active SSE clients. Persisted job_events act as the recovery source.
type Hub struct {
	pool   *pgxpool.Pool
	q      *sqlcgen.Queries
	logger *slog.Logger

	mu          sync.RWMutex
	subscribers map[chan EventDTO]struct{}
}

func NewHub(pool *pgxpool.Pool, logger *slog.Logger) *Hub {
	return &Hub{
		pool:        pool,
		q:           sqlcgen.New(pool),
		logger:      logger,
		subscribers: make(map[chan EventDTO]struct{}),
	}
}

// Subscribe registers a buffered channel to receive live job events.
func (h *Hub) Subscribe() (chan EventDTO, func()) {
	ch := make(chan EventDTO, 128)
	h.mu.Lock()
	h.subscribers[ch] = struct{}{}
	h.mu.Unlock()

	unsub := func() {
		h.mu.Lock()
		if _, ok := h.subscribers[ch]; ok {
			delete(h.subscribers, ch)
			close(ch)
		}
		h.mu.Unlock()
	}
	return ch, unsub
}

func (h *Hub) broadcast(ev EventDTO) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.subscribers {
		select {
		case ch <- ev:
		default:
			// Slow consumer: drop live push; client can recover via Last-Event-ID on reconnect.
		}
	}
}

// ReplayAfter returns persisted events with seq > afterSeq for missed-event recovery.
func (h *Hub) ReplayAfter(ctx context.Context, afterSeq int64, limit int32) ([]EventDTO, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := h.q.ListEventsAfterSeq(ctx, sqlcgen.ListEventsAfterSeqParams{
		Seq:   afterSeq,
		Limit: limit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]EventDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, FromModel(r))
	}
	return out, nil
}

// LatestSeq returns the highest persisted event sequence number.
func (h *Hub) LatestSeq(ctx context.Context) (int64, error) {
	return h.q.GetLatestEventSeq(ctx)
}

// Run maintains a dedicated PostgreSQL LISTEN connection with automatic reconnection.
func (h *Hub) Run(ctx context.Context) {
	backoff := 250 * time.Millisecond
	for {
		if ctx.Err() != nil {
			return
		}
		err := h.listenOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		h.logger.Warn("postgres LISTEN loop disconnected; reconnecting", "error", err, "backoff", backoff.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 5*time.Second)
	}
}

func (h *Hub) listenOnce(ctx context.Context) error {
	conn, err := h.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, "LISTEN "+pgNotifyChannel); err != nil {
		return err
	}
	h.logger.Info("sse event hub listening on postgresql channel", "channel", pgNotifyChannel)

	for {
		notification, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			return err
		}
		seq, err := strconv.ParseInt(notification.Payload, 10, 64)
		if err != nil {
			continue
		}
		fetchCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		row, err := h.q.GetEventBySeq(fetchCtx, seq)
		cancel()
		if err != nil {
			h.logger.Warn("failed to fetch notified job event", "seq", seq, "error", err)
			continue
		}
		h.broadcast(FromModel(row))
	}
}
