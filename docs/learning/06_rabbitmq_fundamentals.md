# 06 — RabbitMQ Fundamentals & Reliability Patterns

## The Problem Being Solved
Polling PostgreSQL from 50 workers every 100ms wastes database CPU and adds latency. A dedicated message broker (**RabbitMQ**) pushes work to idle workers in sub-millisecond time while buffering traffic spikes cleanly.

## Core AMQP 0-9-1 Concepts in EventForge (`backend/internal/queue/rabbitmq.go`)
1. **Exchange -> Binding -> Queue**:
   - Exchange: `eventforge.exchange` (`direct`, `durable: true`)
   - Queue: `eventforge.jobs` (`durable: true`)
   - Routing Key: `jobs.dispatch`
   Durable declarations survive RabbitMQ broker restarts.
2. **Persistent Messages**: Every published message sets `DeliveryMode: amqp.Persistent` so RabbitMQ writes it to disk.
3. **Publisher Confirms (`ch.Confirm(false)`)**: Standard AMQP `Publish` is fire-and-forget over TCP — your message can vanish if the broker crashes before flushing. `RabbitPublisher.Publish` waits on `<-p.confirms` until RabbitMQ explicitly confirms receipt before marking `outbox_events.status = 'published'`.
4. **Manual Acknowledgements (`autoAck: false`)**: Workers call `d.Ack()` *only after* PostgreSQL commits the final job state. If a worker is `kill -9`'d mid-execution, RabbitMQ sees the TCP connection drop and immediately redelivers the unacked message to another worker!
5. **Prefetch QoS (`ch.Qos(prefetch, 0, false)`)**: Caps how many unacknowledged messages RabbitMQ pushes to a single worker (`WORKER_PREFETCH=4`), ensuring fair round-robin distribution across multiple workers instead of one fast consumer hoarding the whole queue.
6. **Automatic Reconnection**: Both `RabbitPublisher` and `RabbitConsumer` detect closed connections (`conn.NotifyClose`) and reconnect with exponential backoff.

## Language-Neutral Contract (`backend/internal/queue/contract.go`)
```json
{
  "schema_version": 1,
  "job_id": "fe2fe1c7-c7ab-4fe7-99e5-64ac21ae17e1",
  "job_type": "image.resize",
  "outbox_id": 42,
  "enqueued_at": "2026-12-14T06:14:35Z"
}
```
Notice the message is tiny! It carries only the `job_id` pointer — never raw image bytes.

## Practical Experiment
Open `http://127.0.0.1:15672` (credentials in `.env`), click **Queues -> `eventforge.jobs`**, then stop your worker and run `make demo` 5 times. Watch `Ready` climb to 5, then restart the worker and watch `Unacked` flash and drain to 0.

## Interview Question
**Q: What happens if you set `prefetch = 0` (unlimited) with 2 workers and 100 heavy jobs?**  
**A:** RabbitMQ pushes all 100 messages to whichever worker connects first, starving the second worker and spiking memory on the first worker. Setting `prefetch = WORKER_CONCURRENCY` enforces fair backpressure.

## Exercise
In `backend/internal/queue/rabbitmq.go`, find what happens when `json.Unmarshal(msg.Body, &jobMsg)` fails on a poison/malformed message. Why does it call `msg.Nack(false, false)` instead of `requeue: true`?
