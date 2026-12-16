# 49 — Fan-Out, Fan-In, and Constrained Conditional Branching

## Why It Matters
Real workflows branch into parallel workstreams (fan-out), synchronize before packaging outputs (fan-in), and conditionally skip branches without risking remote code execution.

## Core Concept
1. **Fan-Out & Fan-In**:
   - A node with multiple outgoing edges (or `control.parallel`) marks all downstream siblings `ready` simultaneously so Go and Rust workers process them concurrently.
   - `control.join` waits until all upstream dependencies reach a terminal state, collects their `output_artifact_id`s into `input_artifact_ids`, and passes them downstream (e.g., to `archive.zip`).
2. **Constrained Condition Evaluator (`control.condition`)**:
   - Instead of `eval()` or arbitrary JS/shell execution, EventForge supports a tiny safe operator set (`==`, `!=`, `>`, `>=`, `<`, `<=`, `contains`, `exists`) evaluated against upstream JSON output fields.
   - Edges with `condition_branch: "true"` or `"false"` selectively mark the unchosen branch `skipped` and propagate skips downstream.

## Where It Lives in EventForge
- Condition Evaluator: `backend/internal/workflows/engine.go` (`EvaluateCondition`)
- Fan-in & Skip Propagation: `backend/internal/workflows/runtime.go` (`AdvanceRun`)
- Unit Tests: `backend/internal/workflows/workflows_test.go`

## Common Mistakes
- Failing to propagate `skipped` status downstream, leaving a join node stuck in `waiting` forever.
- Allowing user-provided expressions to invoke arbitrary functions or OS commands.

## Hands-On Experiment
Inspect `TestEvaluateCondition` in `backend/internal/workflows/workflows_test.go` and add a test case for `width >= 800`.

## Interview Check
- How should a `control.join` node behave if one upstream branch succeeded and another was skipped by a condition vs failed with an error?
