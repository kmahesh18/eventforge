# 18 — Priority Scheduling & Anti-Starvation

## The Problem Being Solved
A user resizing a single profile photo (`critical`) shouldn't wait behind a 100-file background archival batch (`low`). At the same time, `low`-priority jobs must never starve forever under steady `high`/`critical` load.

## Design Decision: 4 Priority Queues + Weighted Fair Scheduling
In `backend/internal/queue/rabbitmq.go`:
- **Queues**: `eventforge.jobs.critical`, `.high`, `.normal`, `.low`
- **Routing**: `queue.RoutingKeyForPriority(priority)` routes each job to its lane.
- **Weighted Fair Consumer**: `RabbitConsumer` polls the 4 lanes using the rotating schedule `[0, 0, 1, 0, 2, 0, 1, 3]` (`critical` 4 turns, `high` 2 turns, `normal` 1 turn, `low` 1 turn per 8-slot cycle).
- **Prefetch Tuning**: Global channel QoS (`ch.Qos(prefetch, 0, true)`) bounds total unacked messages across all 4 queues so a worker doesn't hoard 50 `low`-priority messages before a `critical` job arrives (minimizing **priority inversion**).

## Honest Ordering Guarantees
With multiple concurrent workers, EventForge provides **probabilistic priority preference**, NOT strict global FIFO ordering across distributed processes. Running jobs are never preempted when a higher-priority job arrives.

## Exercise
Look at `schedule := []int{0, 0, 1, 0, 2, 0, 1, 3}` in `backend/internal/queue/rabbitmq.go`. Under a saturated backlog in all 4 queues, what percentage of worker slots go to `critical`, `high`, `normal`, and `low`?
