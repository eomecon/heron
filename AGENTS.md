# AGENTS.md

Project conventions for AI coding agents (Codex CLI / Claude Code / Cursor). **Read this before changing code.**

## Language

Plain Go 1.24+, no language extensions: every source file is `.go`, and `gofmt` / `go vet` /
`go test` are the whole toolchain.

## What this project is

A coding agent that sends one bash command per turn: CLI and Go library, with SWE-bench batch runs.
The consumer is a human user or an evaluation harness.

Stack: **Go 1.24+ (stdlib `net/http`, `go:embed`)**. Supports three action protocols (toolcall / text / responses) and two transports, sharing the same quota, observation truncation, and trajectory format.

## Build & Test

```sh
go build ./...
go vet ./...
go test ./...
```

## Key Design Decisions

- **One bash command per turn**: model sends one command, execution output fed back, loop until done or limit.
- **Trajectory format**: follows mini-swe-agent-1.1, upstream inspector can open directly.
- **Library-first**: `heron.Run` runs the entire loop in one call, implement `Client` interface to take over model calls.

## What Not to Do

- Don't add multi-command turns (one command per turn is the design).
- Don't add interactive mode (agents can't interact).
- Don't add GUI (CLI and library only).
