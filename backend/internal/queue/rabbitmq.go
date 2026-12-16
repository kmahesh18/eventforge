package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// Topology defines the RabbitMQ exchange, priority queues, and DLX names.
type Topology struct {
	Exchange   string
	Queue      string // base queue prefix, e.g. "eventforge.jobs"
	RoutingKey string
}

func (t Topology) DLXExchange() string {
	return t.Exchange + ".dlx"
}

func (t Topology) DLQName() string {
	return t.Queue + ".dlq"
}

type priorityQueueDef struct {
	runtime    string // "auto", "go", or "rust"
	priority   string
	queueName  string
	routingKey string
}

func (t Topology) priorityQueuesForRuntime(rt string) []priorityQueueDef {
	priorities := []struct {
		name string
		num  int32
	}{
		{"critical", 3},
		{"high", 2},
		{"normal", 1},
		{"low", 0},
	}
	defs := make([]priorityQueueDef, 0, 4)
	for _, p := range priorities {
		qName := fmt.Sprintf("%s.%s", t.Queue, p.name)
		if rt == "go" || rt == "rust" {
			qName = fmt.Sprintf("%s.%s.%s", t.Queue, rt, p.name)
		}
		defs = append(defs, priorityQueueDef{
			runtime:    rt,
			priority:   p.name,
			queueName:  qName,
			routingKey: RoutingKeyForRuntimeAndPriority(rt, p.num),
		})
	}
	return defs
}

func (t Topology) allQueues() []priorityQueueDef {
	all := make([]priorityQueueDef, 0, 12)
	all = append(all, t.priorityQueuesForRuntime("auto")...)
	all = append(all, t.priorityQueuesForRuntime("go")...)
	all = append(all, t.priorityQueuesForRuntime("rust")...)
	return all
}

func declareTopology(ch *amqp.Channel, topo Topology) error {
	if err := ch.ExchangeDeclare(topo.Exchange, "direct", true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare exchange %q: %w", topo.Exchange, err)
	}

	dlx := topo.DLXExchange()
	dlq := topo.DLQName()
	if err := ch.ExchangeDeclare(dlx, "direct", true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare dlx %q: %w", dlx, err)
	}
	if _, err := ch.QueueDeclare(dlq, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare dlq %q: %w", dlq, err)
	}
	if err := ch.QueueBind(dlq, RoutingKeyDeadLetter, dlx, false, nil); err != nil {
		return fmt.Errorf("bind dlq %q: %w", dlq, err)
	}

	queueArgs := amqp.Table{
		"x-dead-letter-exchange":    dlx,
		"x-dead-letter-routing-key": RoutingKeyDeadLetter,
	}

	for _, pq := range topo.allQueues() {
		if _, err := ch.QueueDeclare(pq.queueName, true, false, false, false, queueArgs); err != nil {
			return fmt.Errorf("declare queue %q: %w", pq.queueName, err)
		}
		if err := ch.QueueBind(pq.queueName, pq.routingKey, topo.Exchange, false, nil); err != nil {
			return fmt.Errorf("bind queue %q -> %q: %w", pq.queueName, pq.routingKey, err)
		}
	}

	// Backward compatibility: bind legacy RoutingKeyDispatch ("jobs.dispatch") to shared normal queue.
	if err := ch.QueueBind(topo.Queue+".normal", RoutingKeyDispatch, topo.Exchange, false, nil); err != nil {
		return fmt.Errorf("bind legacy routing key: %w", err)
	}
	return nil
}

// RabbitPublisher publishes persistent messages with RabbitMQ publisher confirms,
// mandatory routing checks (NotifyReturn), and automatic reconnection.
type RabbitPublisher struct {
	amqpURL string
	topo    Topology
	logger  *slog.Logger

	mu       sync.Mutex
	conn     *amqp.Connection
	ch       *amqp.Channel
	confirms chan amqp.Confirmation
	returns  chan amqp.Return
	closed   bool
}

func NewRabbitPublisher(amqpURL string, topo Topology, logger *slog.Logger) *RabbitPublisher {
	if topo.RoutingKey == "" {
		topo.RoutingKey = RoutingKeyDispatchNormal
	}
	return &RabbitPublisher{
		amqpURL: amqpURL,
		topo:    topo,
		logger:  logger,
	}
}

func (p *RabbitPublisher) ensureConnected() error {
	if p.closed {
		return errors.New("publisher is closed")
	}
	if p.conn != nil && !p.conn.IsClosed() && p.ch != nil && !p.ch.IsClosed() {
		return nil
	}
	p.resetLocked()

	conn, err := amqp.DialConfig(p.amqpURL, amqp.Config{
		Heartbeat: 10 * time.Second,
		Dial:      amqp.DefaultDial(5 * time.Second),
	})
	if err != nil {
		return fmt.Errorf("dial rabbitmq: %w", err)
	}

	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("open rabbitmq channel: %w", err)
	}

	if err := declareTopology(ch, p.topo); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return err
	}

	if err := ch.Confirm(false); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return fmt.Errorf("enable publisher confirms: %w", err)
	}

	p.conn = conn
	p.ch = ch
	p.confirms = ch.NotifyPublish(make(chan amqp.Confirmation, 1))
	p.returns = ch.NotifyReturn(make(chan amqp.Return, 1))
	p.logger.Info("rabbitmq publisher connected", "exchange", p.topo.Exchange, "queue_prefix", p.topo.Queue)
	return nil
}

func (p *RabbitPublisher) resetLocked() {
	if p.ch != nil {
		_ = p.ch.Close()
		p.ch = nil
	}
	if p.conn != nil {
		_ = p.conn.Close()
		p.conn = nil
	}
	p.confirms = nil
	p.returns = nil
}

func (p *RabbitPublisher) Publish(ctx context.Context, routingKey string, body []byte, messageID string) error {
	if routingKey == "" {
		routingKey = RoutingKeyDispatchNormal
	}
	return p.publishToExchange(ctx, p.topo.Exchange, routingKey, body, messageID)
}

func (p *RabbitPublisher) PublishDeadLetter(ctx context.Context, body []byte, messageID string) error {
	return p.publishToExchange(ctx, p.topo.DLXExchange(), RoutingKeyDeadLetter, body, messageID)
}

func (p *RabbitPublisher) publishToExchange(ctx context.Context, exchange, routingKey string, body []byte, messageID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if err := p.ensureConnected(); err != nil {
		return err
	}

	select {
	case <-p.returns:
	default:
	}

	err := p.ch.PublishWithContext(
		ctx,
		exchange,
		routingKey,
		true,  // mandatory: detect unroutable messages explicitly
		false, // immediate
		amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent,
			MessageId:    messageID,
			Timestamp:    time.Now().UTC(),
			Body:         body,
		},
	)
	if err != nil {
		p.resetLocked()
		return fmt.Errorf("publish message: %w", err)
	}

	var returned *amqp.Return
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ret, ok := <-p.returns:
			if ok {
				r := ret
				returned = &r
			}
		case conf, ok := <-p.confirms:
			if !ok {
				p.resetLocked()
				return errors.New("publisher confirm channel closed")
			}
			if returned != nil {
				return fmt.Errorf("unroutable message returned by broker (code=%d text=%s key=%s)", returned.ReplyCode, returned.ReplyText, returned.RoutingKey)
			}
			if !conf.Ack {
				return errors.New("rabbitmq broker nacked published message")
			}
			return nil
		case <-timer.C:
			p.resetLocked()
			return errors.New("timed out waiting for rabbitmq publisher confirm")
		}
	}
}

func (p *RabbitPublisher) Ping(_ context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ensureConnected()
}

func (p *RabbitPublisher) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	p.resetLocked()
	return nil
}

// RabbitConsumer subscribes to a runtime's dedicated priority queues (e.g. go.{critical..low})
// PLUS the shared auto priority queues ({critical..low}) with weighted fair priority selection.
type RabbitConsumer struct {
	amqpURL     string
	topo        Topology
	runtimeName string // "go" or "rust"
	consumerTag string
	prefetch    int
	logger      *slog.Logger

	mu     sync.Mutex
	conn   *amqp.Connection
	ch     *amqp.Channel
	closed bool
}

func NewRabbitConsumer(amqpURL string, topo Topology, consumerTag string, prefetch int, logger *slog.Logger) *RabbitConsumer {
	return NewRuntimeRabbitConsumer(amqpURL, topo, "go", consumerTag, prefetch, logger)
}

func NewRuntimeRabbitConsumer(amqpURL string, topo Topology, runtimeName, consumerTag string, prefetch int, logger *slog.Logger) *RabbitConsumer {
	if prefetch <= 0 {
		prefetch = 2
	}
	if runtimeName == "" {
		runtimeName = "go"
	}
	return &RabbitConsumer{
		amqpURL:     amqpURL,
		topo:        topo,
		runtimeName: runtimeName,
		consumerTag: consumerTag,
		prefetch:    prefetch,
		logger:      logger,
	}
}

func (c *RabbitConsumer) Consume(ctx context.Context, handler func(ctx context.Context, d Delivery)) error {
	backoff := 500 * time.Millisecond
	maxBackoff := 10 * time.Second

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := c.consumeOnce(ctx, handler)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c.logger.Warn("rabbitmq consumer disconnected; reconnecting", "error", err, "backoff", backoff.String())
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

func (c *RabbitConsumer) consumeOnce(ctx context.Context, handler func(ctx context.Context, d Delivery)) error {
	conn, err := amqp.DialConfig(c.amqpURL, amqp.Config{
		Heartbeat: 10 * time.Second,
		Dial:      amqp.DefaultDial(5 * time.Second),
	})
	if err != nil {
		return fmt.Errorf("dial rabbitmq: %w", err)
	}

	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("open channel: %w", err)
	}

	if err := declareTopology(ch, c.topo); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return err
	}

	if err := ch.Qos(c.prefetch, 0, true); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return fmt.Errorf("set channel qos: %w", err)
	}

	// Subscribe to dedicated runtime queues (0..3) + shared auto queues (4..7).
	qDefs := append(c.topo.priorityQueuesForRuntime(c.runtimeName), c.topo.priorityQueuesForRuntime("auto")...)
	type lane struct {
		def      priorityQueueDef
		tag      string
		messages <-chan amqp.Delivery
	}
	lanes := make([]lane, 0, len(qDefs))
	for _, pq := range qDefs {
		tag := fmt.Sprintf("%s-%s-%s", c.consumerTag, pq.runtime, pq.priority)
		msgs, err := ch.Consume(pq.queueName, tag, false, false, false, false, nil)
		if err != nil {
			_ = ch.Close()
			_ = conn.Close()
			return fmt.Errorf("consume %q: %w", pq.queueName, err)
		}
		lanes = append(lanes, lane{def: pq, tag: tag, messages: msgs})
	}

	c.mu.Lock()
	c.conn = conn
	c.ch = ch
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		for _, l := range lanes {
			_ = ch.Cancel(l.tag, false)
		}
		_ = ch.Close()
		_ = conn.Close()
		c.ch = nil
		c.conn = nil
		c.mu.Unlock()
	}()

	c.logger.Info("rabbitmq runtime consumer connected",
		"runtime", c.runtimeName,
		"queue_prefix", c.topo.Queue,
		"prefetch", c.prefetch,
		"lanes", len(lanes),
	)

	connClose := conn.NotifyClose(make(chan *amqp.Error, 1))

	// Fan-in all 8 lanes onto priority-grouped channels so idle select is clean and zero-busy-wait.
	// Lanes: 0=rt.crit, 1=rt.high, 2=rt.norm, 3=rt.low, 4=auto.crit, 5=auto.high, 6=auto.norm, 7=auto.low
	schedule := []int{0, 4, 1, 5, 0, 4, 2, 6, 1, 5, 3, 7}
	turn := 0

	dispatch := func(qName string, msg amqp.Delivery) {
		var jobMsg JobMessage
		if err := json.Unmarshal(msg.Body, &jobMsg); err != nil {
			c.logger.Error("malformed job message; nacking to DLX without requeue", "queue", qName, "error", err)
			_ = msg.Nack(false, false)
			return
		}
		raw := make([]byte, len(msg.Body))
		copy(raw, msg.Body)
		d := msg
		handler(ctx, Delivery{
			Message:     jobMsg,
			RawBody:     raw,
			QueueName:   qName,
			Redelivered: d.Redelivered,
			Ack:         func() error { return d.Ack(false) },
			Nack:        func(requeue bool) error { return d.Nack(false, requeue) },
		})
	}

	for {
		picked := false
		for offset := 0; offset < len(schedule); offset++ {
			idx := schedule[(turn+offset)%len(schedule)]
			select {
			case msg, ok := <-lanes[idx].messages:
				if !ok {
					return errors.New("delivery channel closed")
				}
				turn = (turn + offset + 1) % len(schedule)
				dispatch(lanes[idx].def.queueName, msg)
				picked = true
			default:
			}
			if picked {
				break
			}
		}
		if picked {
			continue
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case amqpErr, ok := <-connClose:
			if !ok {
				return errors.New("rabbitmq connection closed")
			}
			return fmt.Errorf("rabbitmq connection closed: %w", amqpErr)
		case msg, ok := <-lanes[0].messages:
			if !ok {
				return errors.New("channel closed")
			}
			dispatch(lanes[0].def.queueName, msg)
		case msg, ok := <-lanes[4].messages:
			if !ok {
				return errors.New("channel closed")
			}
			dispatch(lanes[4].def.queueName, msg)
		case msg, ok := <-lanes[1].messages:
			if !ok {
				return errors.New("channel closed")
			}
			dispatch(lanes[1].def.queueName, msg)
		case msg, ok := <-lanes[5].messages:
			if !ok {
				return errors.New("channel closed")
			}
			dispatch(lanes[5].def.queueName, msg)
		case msg, ok := <-lanes[2].messages:
			if !ok {
				return errors.New("channel closed")
			}
			dispatch(lanes[2].def.queueName, msg)
		case msg, ok := <-lanes[6].messages:
			if !ok {
				return errors.New("channel closed")
			}
			dispatch(lanes[6].def.queueName, msg)
		case msg, ok := <-lanes[3].messages:
			if !ok {
				return errors.New("channel closed")
			}
			dispatch(lanes[3].def.queueName, msg)
		case msg, ok := <-lanes[7].messages:
			if !ok {
				return errors.New("channel closed")
			}
			dispatch(lanes[7].def.queueName, msg)
		}
	}
}

func (c *RabbitConsumer) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	if c.ch != nil {
		_ = c.ch.Close()
		c.ch = nil
	}
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
	return nil
}

// InspectAllQueues queries live stats for auto, go, rust priority queues + DLQ.
func InspectAllQueues(ctx context.Context, mgmtURL, amqpURL, baseQueue string) []QueueStats {
	topo := Topology{Queue: baseQueue}
	defs := topo.allQueues()
	out := make([]QueueStats, 0, len(defs)+1)
	for _, pq := range defs {
		st := InspectQueue(ctx, mgmtURL, amqpURL, pq.queueName)
		st.Priority = pq.priority
		st.Runtime = pq.runtime
		out = append(out, st)
	}
	dlq := InspectQueue(ctx, mgmtURL, amqpURL, topo.DLQName())
	dlq.Priority = "dlq"
	dlq.Runtime = "all"
	out = append(out, dlq)
	return out
}

func InspectQueue(ctx context.Context, mgmtURL, amqpURL, queueName string) QueueStats {
	stats := QueueStats{Name: queueName}

	if mgmtURL != "" {
		if s, ok := inspectViaMgmtAPI(ctx, mgmtURL, queueName); ok {
			return s
		}
	}

	conn, err := amqp.DialConfig(amqpURL, amqp.Config{Dial: amqp.DefaultDial(2 * time.Second)})
	if err != nil {
		return stats
	}
	defer conn.Close()

	ch, err := conn.Channel()
	if err != nil {
		return stats
	}
	defer ch.Close()

	q, err := ch.QueueDeclarePassive(queueName, true, false, false, false, nil)
	if err != nil {
		stats.BrokerReachable = true
		return stats
	}

	stats.BrokerReachable = true
	stats.MessagesReady = q.Messages
	stats.MessagesTotal = q.Messages
	stats.Consumers = q.Consumers
	return stats
}

func inspectViaMgmtAPI(ctx context.Context, mgmtURL, queueName string) (QueueStats, bool) {
	base := strings.TrimRight(mgmtURL, "/")
	endpoint := fmt.Sprintf("%s/api/queues/%%2F/%s", base, url.PathEscape(queueName))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return QueueStats{}, false
	}

	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return QueueStats{}, false
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return QueueStats{Name: queueName, BrokerReachable: true}, true
	}
	if resp.StatusCode != http.StatusOK {
		return QueueStats{}, false
	}

	var payload struct {
		Name                   string `json:"name"`
		Messages               int    `json:"messages"`
		MessagesReady          int    `json:"messages_ready"`
		MessagesUnacknowledged int    `json:"messages_unacknowledged"`
		Consumers              int    `json:"consumers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return QueueStats{}, false
	}

	return QueueStats{
		Name:            queueName,
		MessagesReady:   payload.MessagesReady,
		MessagesUnacked: payload.MessagesUnacknowledged,
		MessagesTotal:   payload.Messages,
		Consumers:       payload.Consumers,
		BrokerReachable: true,
	}, true
}
