# 69 — Grafana Dashboards as Code

## What Problem It Solves
Hand-clicking dashboards in a UI is fragile — they disappear when a container restarts and cannot be code-reviewed in Git.

## How It Works Internally
EventForge auto-provisions Grafana (`grafana/grafana:11.5.2`) via mounted YAML and JSON files:
- `datasources.yml` wires **Prometheus**, **Loki** (with `trace_id` derived field linking to Tempo!), and **Tempo**.
- `dashboards.yml` loads 5 version-controlled JSON dashboards (`platform-overview.json`, `worker-performance.json`, `reliability.json`, `infrastructure.json`, `workflow-performance.json`).

## Where It Lives
- Provisioning: `infra/observability/grafana/provisioning/`
- Dashboards: `infra/observability/grafana/dashboards/`

## Inspect & Experiment
```bash
make monitoring-up
curl -sf http://127.0.0.1:3005/api/search | jq '.[].title'
```

## Interview Question
How does Grafana correlate a log line in Loki directly to a distributed trace in Tempo?
