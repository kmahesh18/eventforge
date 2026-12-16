# 54 — Designing Ergonomic TypeScript SDKs

## Why It Matters
Server-side Node.js and Bun backends expect first-class TypeScript types, native `fetch` + `AbortSignal` cancellation, and strict separation from browser bundles so secret API keys never leak to clients.

## Core Concept
`sdks/typescript/` compiles `@eventforge/sdk` to ESM with full `.d.ts` declarations:
- **AbortSignal Support**: Every request and `wait()` loop accepts an `AbortSignal` so callers can cancel pending polls cleanly.
- **Typed Domain Models**: `Job`, `Artifact`, `WorkflowRun`, `SubmitJobOptions`, and `EventForgeApiError` give compile-time autocomplete and error narrowing.
- **Server-Side Security Warning**: `sdks/typescript/README.md` explicitly documents keeping `ef_live_...` API keys in server environment variables, never in Vite/Next.js public client bundles.

## Where It Lives in EventForge
- Source: `sdks/typescript/src/index.ts`
- Tests: `sdks/typescript/src/client.test.ts`
- Package Config: `sdks/typescript/package.json`

## Common Mistakes
- Shipping uncompiled `.ts` files without `dist/*.d.ts` type declarations.
- Ignoring `AbortSignal` inside polling loops, causing leaked timers on request cancellation.

## Hands-On Experiment
```bash
cd sdks/typescript && pnpm build && pnpm test
```

## Interview Check
- Why should an SDK expose a single typed error class (`EventForgeApiError` with `status`, `code`, `requestId`) instead of throwing raw `Error(response.statusText)`?
