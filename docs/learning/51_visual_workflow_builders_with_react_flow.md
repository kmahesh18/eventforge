# 51 — Visual Workflow Builders with React Flow

## Why It Matters
Developers understand parallel pipelines much faster when they can see, drag, connect, and watch nodes light up with live execution states instead of hand-editing nested JSON.

## Core Concept
EventForge's `/workflows` page uses `@xyflow/react` styled with the editorial Warm Paper, Vermilion, and Sage design tokens:
- **Graph State <-> Backend Contract**: React Flow `Node[]` and `Edge[]` map cleanly to `workflow_nodes` (`node_key`, `node_type`, `label`, `config`, `position_x`, `position_y`) and `workflow_edges` (`source_node_key`, `target_node_key`, `condition_branch`).
- **Live Execution Overlay**: When a run is active, the UI polls the authoritative `workflow_runs/{id}` endpoint and maps each `workflow_node_runs.status` (`waiting`, `ready`, `running`, `succeeded`, `failed`, `skipped`, `cancelled`) to distinct node borders and animated edges — never faking progress.
- **Templates**: 5 verified templates (Image Optimization, Dataset Processing, Asset Generation Fan-Out/Fan-In, CSV Analysis, Scheduled Checksum) seed valid graphs without polluting user data.

## Where It Lives in EventForge
- Visual Builder: `apps/web/src/pages/WorkflowsPage.tsx`
- API Client: `apps/web/src/lib/platformApi.ts`

## Common Mistakes
- Treating React Flow's local state as the source of truth for execution status.
- Allowing users to export/import JSON without running server-side DAG validation on save.

## Hands-On Experiment
Open `http://127.0.0.1:5173/workflows`, load the **Asset Generation Pipeline** template, drag nodes around, click **Save Version**, and export the JSON definition.

## Interview Check
- How do you keep a visual canvas responsive when displaying live execution updates for a 50-node DAG?
