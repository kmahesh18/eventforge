# 76 — Infrastructure as Code (IaC) Principles

## What Problem It Solves
Clicking through cloud consoles to create S3 buckets, SQS queues, and DLQ redrive policies creates undocumented "snowflake" environments that are impossible to reproduce reliably.

## How It Works Internally
IaC declares desired cloud resources in version-controlled `.tf` files. The engine computes a dependency graph (e.g., create `aws_sqs_queue.dlq` before attaching its ARN to `aws_sqs_queue.jobs.redrive_policy`), compares desired config against **state**, shows an exact **plan** diff, and applies only the delta.

## Where It Lives
- Modules: `infra/opentofu/modules/{storage,messaging}/main.tf`
- Local Environment: `infra/opentofu/environments/local/`

## Interview Question
What is infrastructure drift, and how does `tofu plan` detect it?
