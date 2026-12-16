## Summary
Explain what this PR changes and why.

## Architectural Invariants Checklist
- [ ] PostgreSQL remains the authoritative source of job state.
- [ ] Outbox writes are atomic inside the job transaction.
- [ ] Leases remain fenced (`status = 'running' AND lease_token = $2`).
- [ ] RabbitMQ acks happen strictly after durable DB commit.
- [ ] No secrets, `.env`, `.tfstate`, or `.kubeconfig` files are committed.

## Verification
- [ ] `make test-all`
