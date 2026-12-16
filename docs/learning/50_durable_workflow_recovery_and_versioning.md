# 50 — Durable Workflow Recovery and Immutability via Versioning

## Why It Matters
If a user edits a workflow while 20 runs are in flight, mutating the graph in place corrupts running executions. And if the orchestrator restarts mid-run, in-flight workflows must resume seamlessly.

## Core Concept
1. **Immutable Workflow Versions**:
   - Every save creates a new `workflow_versions` row (`version_number` 1, 2, 3...) with its own frozen `workflow_nodes` and `workflow_edges`.
   - Each `workflow_runs` row pins `workflow_version_id`, so active runs finish on the exact DAG they started with.
2. **Crash-Safe Orchestration Loop**:
   - `workflow_node_runs` has `UNIQUE (workflow_run_id, node_key)` and stores the linked `job_id`.
   - `publisher` runs `TickActiveRuns` every second: it syncs `running` node runs against their authoritative `jobs` rows, marks newly satisfied downstream nodes `ready`, and dispatches jobs inside a transaction with the outbox.
   - If `publisher` or `api` crashes and restarts, the next tick picks up from the exact PostgreSQL state with zero duplicate node scheduling.

## Where It Lives in EventForge
- Durable Loop: `backend/internal/workflows/runtime.go` (`TickActiveRuns`, `AdvanceRun`)
- Runner: `backend/cmd/publisher/main.go`

## Common Mistakes
- Updating `workflow_nodes` in place instead of versioning them.
- Dispatching a node's job without a unique `(workflow_run_id, node_key)` guard, risking duplicate jobs on retry.

## Hands-On Experiment
Start a workflow with a `control.delay` node, restart the `publisher` tmux window mid-delay, and observe the workflow completing cleanly after `publisher` comes back up.

## Interview Check
- Why does storing `job_id` on `workflow_node_runs` make orchestrator ticks idempotent?
