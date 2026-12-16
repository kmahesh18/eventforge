# EventForge — Local AWS-Compatible & OpenTofu Labs

All AWS-compatible labs run against the free local emulator (`localstack/localstack:3.8`) bound strictly to `127.0.0.1:4566` with dummy credentials (`test` / `test`). Real AWS credentials are NEVER read or used.

## 1. Start the Local AWS Emulator
```bash
make aws-local-up
curl -sf http://127.0.0.1:4566/_localstack/health | jq .
```

## 2. Provision S3 Bucket & SQS Queues with OpenTofu
```bash
make tofu-plan
make tofu-apply
```
Inspect the generated outputs (`artifact_bucket_name`, `sqs_queue_url`, `sqs_dlq_url`). Configuration lives in `infra/opentofu/environments/local/main.tf` and `infra/opentofu/modules/{storage,messaging}/main.tf`.

## 3. Verify S3-Compatible Artifact Storage
```bash
cd backend && S3_ENDPOINT=http://127.0.0.1:4566 go test -v -count=1 -run TestS3StoreIntegration ./internal/storage/...
```
To run the full API/Worker stack against local S3 instead of `.data/artifacts`, set:
```bash
STORAGE_PROVIDER=s3 S3_ENDPOINT=http://127.0.0.1:4566 S3_BUCKET=eventforge-artifacts S3_ACCESS_KEY_ID=test S3_SECRET_ACCESS_KEY=test
```

## 4. Verify SQS-Compatible Job Transport
```bash
cd backend && SQS_ENDPOINT=http://127.0.0.1:4566 go test -v -count=1 -run TestSQSTransportIntegration ./internal/queue/...
```

## 5. Run the Local Serverless S3-Trigger Demonstration
```bash
python3 infra/serverless/handler.py
```

## 6. Clean Up
```bash
make aws-local-down
```

## Local Emulation Limitations
- Local S3/SQS does not enforce IAM policies, KMS encryption, or multi-AZ durability identically to AWS.
- SQS standard queues provide at-least-once best-effort ordering and no native priority lanes (unlike RabbitMQ's 12 priority+runtime queues).
