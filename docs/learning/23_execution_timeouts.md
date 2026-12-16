# 23 — Execution Timeouts & Cooperative Cancellation in Go

## The Problem Being Solved
A hung handler or pathological input can tie up a worker slot indefinitely if there is no execution deadline.

## How EventForge Enforces Deadlines (`backend/internal/worker/worker.go`)
Before invoking `handler.Execute`, the worker wraps the execution context:
```go
execCtx, cancelTimeout := context.WithTimeout(parentCtx, time.Duration(claimedJob.TimeoutSeconds)*time.Second)
defer cancelTimeout()
```
- **Cooperative handlers** (`file.checksum`, `csv.analyze`, `archive.zip`, `debug.chaos`) check `ctx.Err()` on every chunk/row/loop iteration and exit immediately when the deadline fires, returning `context.DeadlineExceeded` (`failure_class = 'timeout'`).
- **Honest Limitation of Pure CPU Loops**: Go cannot forcibly kill a goroutine mid-call inside a third-party C/Go inner loop (such as a single `draw.CatmullRom.Scale` pass on a massive image) until that call returns or checks `ctx.Err()`. We mitigate this by checking `ctx.Err()` between decode/resize/encode stages AND enforcing `MAX_IMAGE_PIXELS` (40M px) upfront so no single stage can run unboundedly!

## Exercise
Open `backend/internal/handlers/csv_analyze.go` and find where `ctx.Err()` is checked inside the row streaming loop. What would happen on a 400,000-row CSV if that check were omitted?
