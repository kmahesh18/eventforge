# 47 — DAG Workflow Orchestration Basics

## Why It Matters
Real media and data pipelines are rarely single isolated jobs. Teams need multi-step graphs where the output artifact of Step A feeds Step B and Step C in parallel, and Step D waits for both before zipping the results.

## Core Concept
EventForge models workflows as **Directed Acyclic Graphs (DAGs)** persisted in PostgreSQL (`workflows`, `workflow_versions`, `workflow_nodes`, `workflow_edges`, `workflow_runs`, `workflow_node_runs`).
- Rather than building a second worker runtime, EventForge **compiles ready DAG nodes into ordinary EventForge jobs** (`image.resize`, `image.thumbnail`, `archive.zip`, `file.blake3`, etc.).
- Every node inherits existing transactional outbox delivery, Rust/Go runtime routing, fenced leases, automatic retries, and dead-lettering for free.

## Where It Lives in EventForge
- Graph Engine: `backend/internal/workflows/engine.go`
- Durable Runtime: `backend/internal/workflows/runtime.go` (`StartRun`, `AdvanceRun`, `TickActiveRuns`)
- Schema: `backend/db/migrations/00004_phase4_platform.sql`

## Common Mistakes
- Keeping workflow execution state in browser memory or a single API process's RAM (lost on restart).
- Allowing arbitrary `eval()` or shell commands inside workflow nodes.

## Hands-On Experiment
Run `bash scripts/test-phase4-e2e.sh` and observe Step 5 executing a live 5-node polyglot DAG:
`input.artifact` -> parallel Rust `image.resize` + Rust `image.thumbnail` -> `control.join` -> Go `archive.zip`.

## Interview Check
- What are the advantages of compiling workflow nodes into standard queue jobs vs executing them inside the orchestrator process?
