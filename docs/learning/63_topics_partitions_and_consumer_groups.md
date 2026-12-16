# 63 — Kafka Topics, Partitions, and Consumer Groups

## What Problem It Solves
Multiple downstream teams (execution analytics, billing/usage aggregation, audit warehousing) need to read the same event stream independently without blocking or interfering with each other.

## How It Works Internally
- **Topics & Partitions**: `eventforge.events` is split into 3 partitions. EventForge keys records by `project_id` (falling back to `resource_id`), guaranteeing per-project ordering within a partition.
- **Consumer Groups**: Each group tracks its own committed offsets. EventForge runs two independent groups:
  1. `eventforge-execution-analytics` -> populates `execution_analytics`.
  2. `eventforge-project-usage` -> aggregates `project_usage_daily`.

## Where It Lives
- Consumer groups: `backend/internal/streaming/kafka.go` (`RunConsumerGroup`, `ApplyExecutionAnalytics`, `ApplyProjectUsage`)
- Tests: `backend/internal/streaming/kafka_test.go`

## Inspect & Experiment
```bash
docker exec eventforge-kafka-1 /opt/kafka/bin/kafka-consumer-groups.sh --bootstrap-server 127.0.0.1:9092 --list
```

## Interview Question
What happens if you add a 4th consumer instance to a consumer group subscribed to a 3-partition topic?
