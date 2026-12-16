# 62 — Apache Kafka Fundamentals (KRaft Mode)

## What Problem It Solves
RabbitMQ deletes a job message once a worker acknowledges it — great for work queues, terrible if you later want to build a new analytics table or replay last week's execution events.

## How It Works Internally
Apache Kafka is a distributed, append-only commit log. Messages stay on disk for a configured retention period even after consumers read them. Modern Kafka (`apache/kafka:3.9.0`) uses **KRaft** (built-in Raft metadata quorum), eliminating ZooKeeper completely.

## Why It Is Used in EventForge
EventForge keeps **RabbitMQ** for low-latency work dispatch and adds **Kafka** (`--profile streaming`) for replayable execution analytics (`job.submitted`, `job.succeeded`, `job.failed`, `workflow.*`). A separate `kafka_outbox_events` table ensures Kafka downtime NEVER blocks RabbitMQ job execution.

## Where It Lives
- Compose profile: `compose.yaml` (`kafka`, `profiles: ["streaming"]`)
- Outbox table: `backend/db/migrations/00005_phase5_infrastructure.sql` (`kafka_outbox_events`)
- Relay & Consumers: `backend/internal/streaming/kafka.go`

## Inspect & Experiment
```bash
make kafka-up
docker exec eventforge-kafka-1 /opt/kafka/bin/kafka-topics.sh --bootstrap-server 127.0.0.1:9092 --list
```

## Trade-Offs
Single-broker local Kafka (`replication-factor=1`) has zero broker fault tolerance; production MSK/Kafka uses 3+ brokers with `replication-factor=3` and `min.insync.replicas=2`.

## Interview Question
Why does EventForge use both RabbitMQ and Kafka instead of replacing RabbitMQ with Kafka?
