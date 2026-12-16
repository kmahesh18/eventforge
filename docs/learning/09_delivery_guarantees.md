# 09 — Delivery Guarantees: Why "Exactly-Once" Is a Myth

## The Problem Being Solved
In distributed systems, networks drop packets, processes crash right after sending an ACK, and brokers redeliver unacknowledged messages. Understanding delivery semantics prevents subtle data corruption bugs.

## The Three Semantics in Simple English
1. **At-Most-Once** ("fire and forget"): Auto-ack on receive. Fast, never duplicates, but **loses jobs** if a worker crashes mid-execution.
2. **At-Least-Once** ("ack after commit"): Manual ack *only after* durable work commits. Never loses jobs, but **duplicates can occur** if a worker crashes between DB commit and AMQP ack, or if the outbox publisher crashes between confirm and DB commit.
3. **Effectively-Once (At-Least-Once + Idempotent Execution)**: True network-level exactly-once delivery across two independent systems (TCP + RabbitMQ + PostgreSQL) is impossible in the general case (Two Generals' Problem). Instead, production systems combine **at-least-once delivery** with **idempotent state transitions** so duplicate deliveries have zero observable side effects!

## EventForge's Exact Guarantees
- **Broker delivery**: **At-least-once** (Outbox + RabbitMQ persistent queues + publisher confirms + manual consumer acks).
- **Database state machine**: **Single-winner atomic transitions** (`ClaimJob` requires `status IN ('pending', 'queued')`; `CompleteJobSuccess` requires `status = 'running' AND lease_token = $2`).
- **Result**: If RabbitMQ delivers `job_id = X` twice, the second delivery sees `ClaimJob` return `ErrNoRows`, logs *"skipping duplicate or already-claimed delivery"*, and acks immediately without re-running the handler!

## What About Side Effects Outside PostgreSQL?
Our handlers write output artifacts to local storage *before* `CompleteJobSuccess` commits. If a worker is fenced out after writing a file, an unreferenced file could remain on disk until retention cleanup — a textbook example of why external side effects (like charging a credit card or sending an email) require downstream idempotency keys too.

## Practical Experiment
Review step 7 of `backend/internal/integration/integration_test.go`, where we manually publish a duplicate `JobMessage` for an already-`succeeded` job and assert `attempt_count` stays `1`.

## Interview Question
**Q: A candidate claims their RabbitMQ + PostgreSQL queue provides "exactly-once execution." How do you probe that claim?**  
**A:** Ask what happens when the worker commits `status = 'succeeded'` to PostgreSQL and then loses power 1 millisecond *before* sending `basic.ack` to RabbitMQ. RabbitMQ *must* redeliver the message. The only way to achieve effectively-once behavior is idempotent claim/finalization in the authoritative store.

## Exercise
Trace both possible duplicate-delivery paths in EventForge (publisher-side crash and worker-side crash) and explain which SQL `WHERE` clause protects the job in each case.
