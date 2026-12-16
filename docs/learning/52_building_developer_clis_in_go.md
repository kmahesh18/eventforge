# 52 — Building Developer CLIs in Go (Cobra)

## Why It Matters
Power users and CI scripts want one-line commands (`eventforge run image.resize --file photo.png --width 1280 --runtime rust`) with predictable exit codes and machine-readable `--json` output.

## Core Concept
The `eventforge` CLI (`cli/cmd/eventforge/main.go`) is a standalone Go module built with `github.com/spf13/cobra`:
- **Credential Hygiene**: `eventforge login` stores config in `~/.config/eventforge/config.json` with `0600` permissions; `EVENTFORGE_API_KEY` and `EVENTFORGE_API_URL` env vars override disk config for CI. Complete secrets are never printed in `whoami` or standard logs.
- **Ergonomic Shortcuts**: `eventforge run <job_type> --file <path>` handles multipart artifact upload, job submission, polling until terminal status, and optional `--out` artifact download in one command.
- **Scriptability**: Every major subcommand supports `--json` and returns non-zero exit codes on HTTP or job failure.

## Where It Lives in EventForge
- CLI Entrypoint: `cli/cmd/eventforge/main.go`
- Module: `cli/go.mod`
- Build Target: `make cli-build` -> `cli/bin/eventforge`

## Common Mistakes
- Printing API keys to stdout/stderr during verbose errors.
- Mixing human-readable progress text into stdout when `--json` is requested (breaks `jq` pipelines).

## Hands-On Experiment
```bash
make cli-build
./cli/bin/eventforge version
./cli/bin/eventforge --help
```

## Interview Check
- Why should a CLI write human status messages to `stderr` when `--json` output is written to `stdout`?
