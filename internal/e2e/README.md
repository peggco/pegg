# E2E Tests

Pegg keeps fast unit tests in `make test` and runs a deterministic end-to-end
suite with `make e2e`. Run the end-to-end suite after every update; CI runs it on
every pull request and push to `main`.

## Commands

```bash
# Unit and package tests (fast, no external services)
make test

# Full end-to-end suite (real pegg binary + local mock LLM)
make e2e

# Only Go-side end-to-end tests
bash scripts/e2e/run.sh --go-only
```

The runner builds `bin/pegg` and `bin/pegg-e2e-fixture`, starts a local
OpenAI-compatible mock LLM, then runs:

- Go system tests: CLI, ACP server, HTTP server, TUI (simulated screen), SDK,
  MCP, LSP, permissions/judge, skills/rules, memory, compaction
- Desktop: Go ACP client/backend and React UI flow tests
- Shared chat UI flow tests used by VS Code and IntelliJ
- VS Code extension controller and webview contract tests
- IntelliJ plugin tests via `./gradlew e2eTest`

Each step prints `PASS` or `FAIL` in the final summary and the runner exits
non-zero if anything fails.

## Prerequisites

- Go (the version in `go.mod`)
- Node.js 20+ with dependencies installed:
  `npm --prefix pkg/chat-ui ci`, `npm --prefix pkg/desktop/frontend ci`,
  `npm --prefix pkg/vscode ci`, `npm --prefix pkg/intellij ci`
- JDK 21 for the IntelliJ step
- On Linux, GTK/WebKitGTK headers for desktop Go tests:
  `libgtk-3-dev` and `libwebkit2gtk-4.1-dev`

Use `--skip-intellij` when Java tooling is not installed locally.

## Fixtures

`internal/e2e/fixtures` provides `pegg-e2e-fixture` with three modes:

- `mock-llm`: stateless OpenAI-compatible chat completions (streaming and
  non-streaming), model listing, decision responses (noul/choice/score), and a
  request log. Behavior is selected by the requested model id, for example
  `e2e-echo`, `e2e-tools`, `e2e-edit`, `e2e-permission`, `e2e-ask`,
  `e2e-subagent`, `e2e-slow`, `e2e-mcp`, `e2e-lsp`, `e2e-decision-allow`, and
  `e2e-decision-deny`. Because scenarios inspect the request messages, they are
  parallel-safe.
- `mock-mcp`: stdio MCP server exposing an `e2e_echo` tool.
- `mock-lsp`: stdio LSP server publishing a deterministic diagnostic on file
  open/change/save and writing a marker file on shutdown when
  `PEGG_E2E_LSP_MARKER` is set.

### Mock LLM HTTP endpoints

The base URL has no `/v1` suffix; providers are configured with `base_url` set to
`<base>/v1`. Endpoints:

```
GET    /health                  -> 200 {"ok":true}
GET    /v1/models               -> scenario models plus decision models
POST   /v1/chat/completions     -> OpenAI Chat Completions, streaming (SSE) and JSON
POST   /decisions               -> decision.Response for noul/choice/score questions
GET    /models.json             -> empty metadata map for offline pricing fetches
GET    /__requests              -> recorded request log
DELETE /__requests              -> clear the request log
```

Decision models are returned by `/v1/models` with a `config`/`base_url` pointing
at `<base>/decisions`, and their IDs contain `decision` so `IsDecisionModel`
filters them out of the LLM model list.

### Scenario models

Behavior is selected by the requested model ID and decided from the request's
messages/tools on every call, so scenarios are parallel-safe:

- `e2e-echo`: streams/returns reasoning plus `E2E echo: <last user text>` and
  usage.
- `e2e-tools`: first turn calls `read {"filePath":"probe.txt"}`; after a tool
  result, returns final text including the tool output.
- `e2e-edit`: first turn calls `write {"filePath":"e2e_edit.txt","content":"edited by e2e"}`;
  after a tool result, returns final text.
- `e2e-shell`: first turn calls `bash {"command":"printf e2e-shell-ok",...}`;
  after a tool result, returns final text including the tool output.
- `e2e-permission`: first turn calls `bash {"command":"printf permission-ok > permission_probe.txt",...}`;
  after a tool result, returns final text including the tool output.
- `e2e-ask`: first turn calls `askuserquestion` for question ID `e2e-answer`;
  after the answer tool result, returns final text including it.
- `e2e-subagent`: requests without the `task` tool return `subagent finding: 42`
  directly. Otherwise the first turn calls `task` with subagent_type `explorer`;
  after the tool result, returns final text including it.
- `e2e-full-tools`: walks sequential single-tool turns (todowrite, glob, grep,
  read, write, bash, loadskill), skipping tools absent from the request; final
  text after.
- `e2e-mcp`: first turn calls the MCP tool ending in `__e2e_echo` (fallback
  `mock__e2e_echo`) with `{"text":"e2e-mcp"}`; final text after the result.
- `e2e-lsp`: first turn calls `write` to create `lsp_probe.go` so LSP diagnostics
  are published/attached; final text after the result.
- `e2e-web`: extracts an `http(s)://127.0.0.1...` URL from the last user text and
  calls `webfetch`; final text after the result.
- `e2e-slow`: streams `E2E slow start`, waits 4 seconds (respecting cancellation),
  then finishes with `E2E slow done`. Non-streaming waits then replies.
- `e2e-error`: first chat request returns HTTP 429
  `{"error":{"message":"rate limited"}}`; later requests return `E2E retry ok`.
- Decision models `e2e-decision-allow` and `e2e-decision-deny`: on `/decisions`,
  model IDs containing `deny` return low noul/score values and other IDs return
  high values; choice questions return the lexicographically first criterion key.
  Answers are keyed by question name with the matching type and a small usage
  block.

### Workspace fixtures

`probe.txt` containing `probe content\n` (for `e2e-tools`, `e2e-full-tools`), and
a project skill `e2e-skill` at `.pegg/skills/e2e-skill/SKILL.md` (for
`e2e-full-tools`). The `internal/e2e/harness` `NewWorkspace` helper creates these
plus `go.mod`, `main.go`, `AGENTS.md`, and `.pegg/rules/`.

### Protocol fixtures

The `pegg-e2e-fixture` binary also exposes `mock-mcp` (stdio MCP server with tool
`e2e_echo` taking `{"text":string}` and returning text `echo: <text>`) and
`mock-lsp` (stdio LSP server publishing a fake diagnostic `e2e fake diagnostic`
with severity 1 line 0 on didOpen/didChange/didSave for any URI, handling
initialize/initialized/shutdown/exit and writing `PEGG_E2E_LSP_MARKER` on
shutdown when that env var is set).

## Isolation and environment

Every test uses a temporary `HOME`, workspace, and config pointing at the mock
LLM, with scheduler/plugins/connect/network paths disabled. Tests never read or
write your real `~/.pegg`.

Environment variables used by the suite:

| Variable | Purpose |
|---|---|
| `PEGG_TEST_BINARY` | Path to the built `pegg` binary |
| `PEGG_E2E_FIXTURE_BIN` | Path to `pegg-e2e-fixture` |
| `PEGG_E2E_LLM_URL` | Base URL of the running mock LLM |
| `PEGG_MODELS_DATA_URL` | Model prices URL, redirected to the mock LLM to keep tests offline |

Go end-to-end tests use the `e2e` build tag, so `go test ./...` stays fast and
does not run them. VS Code, desktop frontend, and chat-ui end-to-end tests live
in separate Vitest configs; IntelliJ end-to-end tests are tagged `e2e` and run
through the Gradle `e2eTest` task.

## Optional real-provider smoke

A single real-provider smoke test can be enabled explicitly with
`PEGG_E2E_REAL_LLM_URL`, `PEGG_E2E_REAL_LLM_MODEL`, and
`PEGG_E2E_REAL_LLM_API_KEY`; it is skipped by default and is not part of CI
because it needs network access and credentials.

## Not covered by the headless suite

Real GUI/IDE hosts (Wails window, VS Code extension host, IntelliJ UI), real
provider/Connect relay traffic, self-update downloads, and microphone/STT
hardware are outside the headless suite. Those areas remain covered by unit
tests or opt-in tests.

## Troubleshooting

- **`missing .../node_modules`** — install dependencies for that package with
  `npm ci` as listed above.
- **`GTK/WebKit development headers are missing`** — install
  `libgtk-3-dev libwebkit2gtk-4.1-dev` or run with a non-desktop target in CI.
- **IntelliJ step fails on Gradle downloads** — ensure JDK 21 is available and
  network access to the Gradle/IntelliJ repositories is allowed, or use
  `--skip-intellij` for local runs.
