# 75 — Helm Packaging, Upgrades, and Rollbacks

## What Problem It Solves
Copying raw YAML manifests for local dev, staging, and production leads to drift. Helm parameterizes Kubernetes manifests into a versioned release package with atomic upgrade history and one-command rollback.

## How It Works Internally
`infra/helm/eventforge/` separates templates (`templates/*.yaml`) from environment overrides (`values.yaml` vs `values-local.yaml`).
- `.bin/helm lint infra/helm/eventforge` validates syntax and best practices.
- `.bin/helm template` renders exact manifests offline for inspection.
- `.bin/helm upgrade --install` applies changes and records a revision (`helm history eventforge`), allowing instant `helm rollback eventforge <rev>`.

## Where It Lives
- Chart: `infra/helm/eventforge/{Chart.yaml,values.yaml,values-local.yaml,templates/}`

## Interview Question
Why should live production secrets never be committed directly inside `values.yaml`?
