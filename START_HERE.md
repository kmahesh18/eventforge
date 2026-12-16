# Start Here — EventForge Quickstart

**EventForge** is an open-source, polyglot (Go + Rust) distributed background job processing, DAG workflow orchestration, and interactive engineering learning platform. It runs 100% free on localhost (`127.0.0.1`).

## 1. Check Your Environment
```bash
make doctor
```

## 2. One-Time Setup & Start (Mixed Go + Rust Stack)
```bash
make setup        # Generates local .env credentials & downloads dependencies
make dev-mixed    # Starts Postgres, RabbitMQ, Go API, Publisher, Go Worker, Rust Worker, and Web UI in tmux
```
*(Prefer pure Docker? Run `make up` instead.)*

## 3. Open the Application
- **Web App**: `http://127.0.0.1:5173`
- **Interactive Learning Centre (83 modules + 100 quizzes)**: `http://127.0.0.1:5173/learn`
- **Live Infrastructure & Topology**: `http://127.0.0.1:5173/infrastructure`
- **REST API**: `http://127.0.0.1:8080/readyz`
- **RabbitMQ Management**: `http://127.0.0.1:15672`

## 4. Create an Account & Submit Your First Job
1. Open `http://127.0.0.1:5173/register` to create a local account and default project.
2. Open **Jobs → Playground** (`/playground`), drag any PNG/JPEG image, pick **Rust** or **Go**, and click **Submit Job**.
3. Watch real-time SSE updates, inspect the execution timeline, and download your processed output.
4. Or test instantly from the terminal: `make demo`

## 5. Shut Down Safely (Preserves All Data)
```bash
tmux kill-session -t eventforge
make infra-down
```
Next: explore `COMMANDS.md`, `LEARNING_ROADMAP.md` (15-day plan), and `TEST_IT_YOURSELF.md`.
