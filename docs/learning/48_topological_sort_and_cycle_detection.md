# 48 — Topological Sort and Cycle Detection (Kahn's Algorithm)

## Why It Matters
If a user connects Node C back to Node A (`A -> B -> C -> A`), an orchestrator without cycle detection would deadlock forever waiting for upstream dependencies that can never complete.

## Core Concept
Before saving a `workflow_version`, EventForge validates the graph with **Kahn's Algorithm** ($O(V + E)$):
1. Compute the **in-degree** (number of incoming edges) for every node.
2. Push all nodes with `in_degree == 0` into a queue.
3. Repeatedly pop a node, append it to the topological order, and decrement the in-degree of its outgoing neighbors (pushing any neighbor whose in-degree reaches `0`).
4. If `len(order) < len(nodes)`, at least one **cycle** exists — reject the definition with HTTP `400 Bad Request`.

## Where It Lives in EventForge
- Validator & Kahn Sort: `backend/internal/workflows/engine.go` (`ValidateGraph`)
- Unit Tests: `backend/internal/workflows/workflows_test.go` (`TestValidateGraphDetectsCycle`, `TestValidateGraphTopologicalOrder`)

## Common Mistakes
- Validating cycles only in the React Flow UI while accepting cyclic JSON on `POST /api/v1/workflows`.
- Forgetting to reject edges referencing unknown `source_node_key` or `target_node_key`.

## Hands-On Experiment
Run `cd backend && go test -v -run TestValidateGraph ./internal/workflows/...` and trace how `ValidateGraph` rejects a 3-node cycle.

## Interview Check
- Why is Kahn's algorithm ($O(V + E)$) especially convenient when you also want to find all initially runnable root nodes?
