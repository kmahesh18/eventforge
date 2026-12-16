# 80 — Serverless Processing and Event-Driven Functions

## What Problem It Solves
Small event-driven glue tasks — like reacting to a new S3 artifact upload and dispatching a checksum or thumbnail job — don't always justify running a dedicated always-on microservice.

## How It Works Internally
`infra/serverless/handler.py` demonstrates a standard `lambda_handler(event, context)` receiving an S3 `ObjectCreated:Put` payload, extracting the bucket/key/artifact metadata, and submitting an authorized `file.blake3` job to EventForge via its scoped API key.
EventForge does **not** depend on Lambda for core execution — workers remain long-lived Go/Rust pools for predictable latency and zero cold-start jitter on heavy image workloads.

## Where It Lives
- Handler: `infra/serverless/handler.py`

## Inspect & Experiment
```bash
python3 infra/serverless/handler.py
```

## Interview Question
When are persistent worker pools (Go/Rust) better than serverless functions (AWS Lambda), and when is serverless better?
