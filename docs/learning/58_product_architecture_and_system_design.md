# 58 — Product Architecture and Information Architecture at Scale

## Why It Matters
As a platform grows from 3 job types to multi-tenant auth, batches, dead letters, performance labs, DAG workflows, schedules, API keys, and webhooks, adding every page to a flat navbar creates visual chaos.

## Core Concept
EventForge Phase 4 organizes the product around **6 top-level user activities** instead of 14 flat links:
1. **Workspace** (`/workspace`, `/workers`, `/performance`, `/datasets`)
2. **Jobs** (`/jobs`, `/playground`, `/batches`, `/dead-letters`)
3. **Workflows** (`/workflows`)
4. **Schedules** (`/schedules`)
5. **Developers** (`/developers`, `/docs`)
6. **Settings** (`/settings`)

Combined with a **Project Switcher** in the header, contextual subnavigation pills, and the `Cmd+K` / `Ctrl+K` Command Palette, every capability stays 1–2 clicks away while preserving the calm Warm Paper + Instrument Serif editorial aesthetic.

## Where It Lives in EventForge
- Shell & Navigation: `apps/web/src/components/Layout.tsx`
- Routing: `apps/web/src/App.tsx`
- Auth & Project Context: `apps/web/src/lib/auth.tsx`

## Common Mistakes
- Bolting on a permanent 260px sidebar with 20 flat links and 4 KPI cards at the top of every view.
- Breaking mobile viewports (`390x844`) with overflowing horizontal nav bars or unscrollable tables.

## Hands-On Experiment
Open `http://127.0.0.1:5173/workflows` in Chrome DevTools Device Toolbar at `1440x900`, `1280x800`, `768x1024`, and `390x844` in both light and dark modes to inspect the responsive layout.

## Interview Check
- How does grouping navigation by user intent ("activity-based IA") scale better than grouping by database table name?
