# 79 — AWS SQS and Messaging Semantics vs RabbitMQ

## What Problem It Solves
Managed cloud teams often prefer serverless Amazon SQS over operating RabbitMQ clusters. EventForge supports `QUEUE_PROVIDER=sqs` alongside default `rabbitmq`.

## Key Semantic Differences (Honest Engineering Comparison)
| Feature | RabbitMQ (Default) | Amazon SQS (Optional) |
| :--- | :--- | :--- |
| Delivery | Push with `basic.qos` prefetch | Pull (`ReceiveMessage` long polling) |
| Priority | 12 explicit priority+runtime queues | No native priority on standard queues |
| Lease / Lock | Channel ack + EventForge PG lease | `VisibilityTimeout` + `ChangeMessageVisibility` |
| Dead Letter | Dead-Letter Exchange (DLX) | `redrive_policy` (`maxReceiveCount`) |

EventForge's PostgreSQL fencing tokens and attempt generations guarantee correctness regardless of which transport delivers the message!

## Where It Lives
- SQS Adapter & Test: `backend/internal/queue/{sqs.go,sqs_test.go}`

## Interview Question
Why must a long-running SQS worker periodically call `ChangeMessageVisibility` (`ExtendVisibility`) while processing a job?
