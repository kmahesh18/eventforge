# 78 — AWS S3 and Object Storage Abstractions

## What Problem It Solves
Local disk storage (`.data/artifacts`) cannot scale across multiple worker hosts or Kubernetes nodes. S3-compatible object storage decouples compute from durable artifact bytes.

## How It Works Internally
EventForge keeps the tiny 3-method `storage.Store` interface (`Put`, `Open`, `Delete`) and adds `storage.S3Store` (`backend/internal/storage/s3.go`) backed by AWS SDK for Go v2:
- Generates server-managed sharded UUID keys (`ab/<uuid>`), preventing path traversal.
- Streams upload through a SHA-256 hasher while enforcing `maxBytes` before `PutObject`.
- Stores `sha256` in object metadata and keeps buckets private (`aws_s3_bucket_public_access_block`).

## Where It Lives
- S3 Adapter & Factory: `backend/internal/storage/{s3.go,factory.go,s3_test.go}`

## Inspect & Experiment
```bash
make aws-local-up
cd backend && S3_ENDPOINT=http://127.0.0.1:4566 go test -v -run TestS3StoreIntegration ./internal/storage/...
```

## Interview Question
Why should object keys always be server-generated UUIDs rather than raw user-uploaded filenames?
