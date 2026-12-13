# heron

<p align="right">
  <a href="README.zh-CN.md">简体中文</a> | <strong>English</strong>
</p>

The model sends one bash command per turn; heron runs it and feeds the output back until the task is submitted or a limit is hit. Use it as a command-line tool or embed the loop as a Go library; SWE-bench batch runs included.

[![go 1.27](https://img.shields.io/badge/go-1.27-00ADD8?style=flat-square)](go.mod)
[![license MIT](https://img.shields.io/badge/license-MIT-blue?style=flat-square)](LICENSE)

[CLI](#cli) · [Go library](#go-library) · [Batch runs](#swe-bench-batch-runs) · [Config](config/mini.yaml) · [Docs](#docs)

```console
$ heron -c config/mini.yaml -print-config "fix the failing test"
task: fix the failing test
agent.step_limit: 0
agent.cost_limit: 3.00
agent.mode: confirm
agent.output_path: 
agent.action_protocol: toolcall
model.transport: 
model.name: deepseek-chat
model.base_url: https://api.deepseek.com
model.api_key_env: DEEPSEEK_API_KEY
model.temperature: 0
environment.timeout: 30
```

Semantics follow [mini-swe-agent](https://github.com/SWE-agent/mini-swe-agent) v2: the Agent only owns the loop; action parsing and observation formatting live in the Model layer. Trajectories are written in `mini-swe-agent-1.1`, which the upstream inspector opens directly. No Python runtime.

## Install

CLI (Go 1.27+, working `bash`):

```bash
go install github.com/eomecon/heron/cmd/heron@latest
```

As a library:

```bash
go get github.com/eomecon/heron
```

Build the CLI from source:

```bash
git clone https://github.com/eomecon/heron.git && cd heron
make build      # produces ./heron
```

## CLI

Keys come from environment variables only, never from the config file:

```bash
export DEEPSEEK_API_KEY=...

# Task as a positional argument; confirm mode asks before every command
heron -c config/mini.yaml "fix the failing test in pkg/parser"

# Stack configs, later files win
heron -c config/mini.yaml -c config/local.yaml "task"

# Dotted overrides for single keys
heron -c config/mini.yaml -o model.temperature=0.5 -o agent.step_limit=20 "task"
```

`config/mini.yaml` points at DeepSeek; switching to any OpenAI-compatible endpoint means changing `model.base_url`, `model.name` and `model.api_key_env`. In `confirm` mode Enter approves one command; typing text rejects it and sends the text back to the model. Commands matching `whitelist_actions` (default `ls`, `cat *`, `git status`, `git diff*`, `pwd`) are never asked about.

### Modes

| Mode | Behavior |
|---|---|
| `confirm` (default) | Ask before every command: Enter approves, text rejects and goes back to the model |
| `yolo` | Run without asking |
| `human` | You type the commands; the model is not called; empty line exits |

`confirm` and `human` need a terminal; without one heron exits instead of running silently.

### Action protocols

| Protocol | Flag | Behavior |
|---|---|---|
| `toolcall` (default) | `-protocol toolcall` | Native function calling; the model returns `tool_calls` |
| `text` | `-protocol text` | The model replies with one ` ```mswea_bash_command ` fenced block, captured by regex |
| `responses` | `-protocol responses` | OpenAI Responses API: `function_call` items plus a flat tool schema |

The `text` protocol requires exactly one fenced block; zero or several count as format errors and are answered with a correction prompt. Exceeding `agent.max_consecutive_format_errors` ends the run. Custom regexes go in `-pattern` or `agent.action_pattern`. `responses` switches to the `/responses` endpoint automatically; `-o model.transport=responses` changes the transport alone.

### Limits and trajectories

| Key | Meaning |
|---|---|
| `agent.step_limit` | Maximum steps, `0` = unlimited (the `bench` config defaults to 250) |
| `agent.cost_limit` | Spend cap in USD, accumulated from `model.price_input` / `price_output` (USD per 1M tokens) |
| `agent.wall_time_limit_seconds` | Wall-clock cap, `0` = unlimited |
| `agent.output_path` | Trajectory path; rewritten every turn, with `exit_status`, `submission` and `model_stats` under `info` |

## Go library

`heron.Run` wraps the whole loop in one call. The default client talks to any OpenAI-compatible gateway: the gateway address and device token go in `Options`, and vendor keys stay on the gateway side.

```go
res, err := heron.Run(ctx, heron.Task{Instruction: "fix the failing test"},
    heron.Options{
        Gateway:  "https://gw.example.com/v1",
        Token:    "device-token",
        MaxSteps: 20,
        OnEvent:  func(e heron.Event) { fmt.Println(e.Kind, e.Detail) },
    })
```

- Different model: `Options.Model`. Full control over model calls: implement the `Client` interface (`Query([]Message) (Message, error)`) and pass it as `Options.Client`; `Gateway`, `Token` and `Model` are then ignored.
- Approval per command: `Mode: heron.ModeConfirm` plus a `Confirm` callback (`Action.Kind` is always `shell`, `Action.Target` is the command text). `ModeConfirm` without a callback fails before any request, never silently falling back to yolo.
- For a custom client to trigger execution, `tool_calls` must sit at the top level of the returned `Message` in OpenAI shape, with `arguments` as a JSON string. Full contract in the [package docs](https://pkg.go.dev/github.com/eomecon/heron).

Runnable example: [examples/run](examples/run/main.go).

## SWE-bench batch runs

```bash
# First 5 Lite instances, in docker sandboxes, 2 workers
export DEEPSEEK_API_KEY=...
heron bench -c config/swebench.yaml -subset lite -slice 0:5 -env docker -w 2 -out runs/lite
```

Output layout:

```
runs/lite/
├── preds.json                       # predictions, read directly by the SWE-bench harness
├── exit_statuses.json               # counts and instance lists per exit status
└── <instance_id>/
    └── <instance_id>.traj.json      # full trajectory for that instance
```

`preds.json` is appended to: an interrupted or split run keeps every finished instance. Reruns skip instances that already have a prediction; add `-redo-existing` to redo them.

Datasets come from three places: `-subset lite` (Hugging Face datasets-server, no Python needed), `-subset ./inst.jsonl`, or `-subset ./inst.json`. Instance fields (`instance_id`, `repo`, `base_commit`, `problem_statement`, …) can be referenced as `{{field}}` in the config templates.

### Selecting instances

```bash
# Regex on instance_id
heron bench -subset lite -filter '^django__'

# expr expression over all dataset fields; a misspelled field selects nothing instead of failing
heron bench -subset lite -filter-expr 'repo contains "django"'

# Both: expr runs first, the regex applies to what is left
heron bench -subset lite -filter-expr 'repo contains "django"' -filter '^django__django-1'
```

### Docker sandbox

One container per instance: `docker run -d` to start it, `docker exec` per command, removed when the instance ends. Image names are derived from the instance id by the SWE-bench convention (`__` → `_1776_`) unless the dataset carries an `image_name`. The first pull is slow; `environment.pull_timeout` defaults to 300 seconds. `forward_env` only forwards variables that exist on the host. `-env local` runs commands directly on the host and is meant for checking the flow, not for scoring.

Unit tests use a fake `docker` binary and only check argv. This script exercises a real daemon: container starts, exit codes propagate, stderr is merged, state and file changes survive across execs, the submit marker is recognized, cwd takes effect, and the container is removed afterwards:

```bash
./scripts/verify-docker.sh              # busybox, about 4MB
./scripts/verify-docker.sh alpine:3.20  # any image with sh
```

## Non-goals

- Bash is the only tool: no built-in file editor, search tool or MCP.
- No web UI and no multi-agent orchestration.
- No model adapter layer (no litellm): an OpenAI-compatible chat/completions or responses endpoint is required.
- No scoring: `preds.json` is handed to the official SWE-bench harness.
- `-env local` provides no isolation and is not a scoring environment.

## Development

```bash
make build   # build to ./heron
make test    # unit tests
make check   # pre-commit: fmt-check + vet + test + lint
```

`make lint` requires golangci-lint built with the same Go version as `go.mod`; official binaries are pinned to an older Go, so install the source build once: `make lint-install`.

## Docs

- [Implementation plan](docs/plan.md): upstream v2 structure mapped onto this repo, responsibilities per package
- [Library vs CLI boundary](docs/library-gap.md): what `Options` still lacks and why
- [XGo notes](docs/xgo-notes.md): language-related probes and findings

## AI Assistance Notice

This project is developed with AI assistance (code, documentation, tests). Please verify and validate on your own when using it. AI-generated content may contain errors or be incomplete.

## License

[MIT](LICENSE)
