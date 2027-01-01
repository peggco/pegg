#!/usr/bin/env bash
set -uo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$REPO_ROOT" || exit 1

GO_ONLY=0
SKIP_INTELLIJ=0
for arg in "$@"; do
  case "$arg" in
    --go-only)
      GO_ONLY=1
      ;;
    --skip-intellij)
      SKIP_INTELLIJ=1
      ;;
    -h|--help)
      echo "Usage: scripts/e2e/run.sh [--go-only] [--skip-intellij]"
      exit 0
      ;;
    *)
      echo "error: unknown argument: $arg" >&2
      exit 2
      ;;
  esac
done

TMP_RUN="$(mktemp -d "${TMPDIR:-/tmp}/pegg-e2e.XXXXXX")" || exit 1
FIXTURE_PID=""

cleanup() {
  trap - EXIT INT TERM
  if [ -n "$FIXTURE_PID" ] && kill -0 "$FIXTURE_PID" 2>/dev/null; then
    kill -TERM "$FIXTURE_PID" 2>/dev/null || true
    local i
    for i in $(seq 1 30); do
      kill -0 "$FIXTURE_PID" 2>/dev/null || break
      sleep 0.1
    done
    kill -KILL "$FIXTURE_PID" 2>/dev/null || true
    wait "$FIXTURE_PID" 2>/dev/null || true
  fi
  rm -rf "$TMP_RUN"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

echo "==> Building pegg and pegg-e2e-fixture"
mkdir -p "$REPO_ROOT/bin"
if ! go build -o "$REPO_ROOT/bin/pegg" ./cmd/pegg; then
  echo "ERROR: failed to build ./cmd/pegg" >&2
  exit 1
fi
if ! go build -o "$REPO_ROOT/bin/pegg-e2e-fixture" ./internal/e2e/fixtures/cmd/pegg-e2e-fixture; then
  echo "ERROR: failed to build ./internal/e2e/fixtures/cmd/pegg-e2e-fixture" >&2
  exit 1
fi

URL_FILE="$TMP_RUN/mock-llm.url"
LOG_FILE="$TMP_RUN/mock-llm.log"
OUT_FILE="$TMP_RUN/mock-llm.out"
ERR_FILE="$TMP_RUN/mock-llm.err"
"$REPO_ROOT/bin/pegg-e2e-fixture" mock-llm -addr 127.0.0.1:0 -url-file "$URL_FILE" -log-file "$LOG_FILE" >"$OUT_FILE" 2>"$ERR_FILE" &
FIXTURE_PID=$!

READY=0
for _ in $(seq 1 200); do
  if [ -s "$URL_FILE" ]; then
    READY=1
    break
  fi
  if ! kill -0 "$FIXTURE_PID" 2>/dev/null; then
    break
  fi
  sleep 0.05
done
if [ "$READY" -ne 1 ]; then
  echo "ERROR: mock LLM fixture failed to start" >&2
  if [ -s "$OUT_FILE" ]; then
    echo "--- fixture stdout ---" >&2
    sed 's/^/  /' "$OUT_FILE" >&2 || true
  fi
  if [ -s "$ERR_FILE" ]; then
    echo "--- fixture stderr ---" >&2
    sed 's/^/  /' "$ERR_FILE" >&2 || true
  fi
  exit 1
fi

PEGG_E2E_LLM_URL="$(tr -d '\r\n' < "$URL_FILE")"
export PEGG_TEST_BINARY="$REPO_ROOT/bin/pegg"
export PEGG_E2E_FIXTURE_BIN="$REPO_ROOT/bin/pegg-e2e-fixture"
export PEGG_E2E_LLM_URL
export PEGG_MODELS_DATA_URL="$PEGG_E2E_LLM_URL/models-v2.json"
echo "Mock LLM listening at $PEGG_E2E_LLM_URL"

STEP_NAMES=()
STEP_STATUS=()
FAILED=0

record_step() {
  STEP_NAMES+=("$1")
  STEP_STATUS+=("$2")
  if [ "$2" != "PASS" ]; then
    FAILED=1
  fi
}

run_step() {
  local name="$1"
  shift
  echo
  echo "==> $name"
  echo "    \$ $*"
  if "$@"; then
    record_step "$name" "PASS"
  else
    record_step "$name" "FAIL"
  fi
}

fail_step() {
  local name="$1"
  shift
  echo
  echo "==> $name"
  echo "ERROR: $*" >&2
  record_step "$name" "FAIL"
}

run_npm_step() {
  local label="$1"
  local dir="$2"
  shift 2
  if [ ! -d "$REPO_ROOT/$dir/node_modules" ]; then
    fail_step "$label" "missing $dir/node_modules; install dependencies with: npm --prefix $dir ci"
    return 0
  fi
  run_step "$label" npm --prefix "$dir" run "$@"
}

run_npm_unit_step() {
  local label="$1"
  local dir="$2"
  local script="$3"
  if [ ! -d "$REPO_ROOT/$dir/node_modules" ]; then
    fail_step "$label" "missing $dir/node_modules; install dependencies with: npm --prefix $dir ci"
    return 0
  fi
  run_step "$label" env -u PEGG_TEST_BINARY -u PEGG_E2E_FIXTURE_BIN -u PEGG_E2E_LLM_URL npm --prefix "$dir" run "$script"
}

run_desktop_go() {
  local label="Desktop Go E2E"
  local tags="e2e gui"
  local frontend="$REPO_ROOT/pkg/desktop/frontend"
  if [ ! -d "$frontend/dist" ] || [ -z "$(ls -A "$frontend/dist" 2>/dev/null)" ]; then
    if [ ! -d "$frontend/node_modules" ]; then
      fail_step "$label" "missing pkg/desktop/frontend/dist; install dependencies with: npm --prefix pkg/desktop/frontend ci"
      return 0
    fi
    if ! npm --prefix "$frontend" run build; then
      fail_step "$label" "desktop frontend build failed"
      return 0
    fi
  fi
  if [ "$(uname -s)" = "Linux" ]; then
    tags="e2e gui webkit2_41"
    if command -v pkg-config >/dev/null 2>&1; then
      if ! pkg-config --exists webkit2gtk-4.1 2>/dev/null || ! pkg-config --exists gtk+-3.0 2>/dev/null; then
        fail_step "$label" "GTK/WebKit development headers are missing; install libgtk-3-dev and libwebkit2gtk-4.1-dev"
        return 0
      fi
    fi
  fi
  run_step "$label" go test -tags "$tags" -count=1 ./pkg/desktop/...
}

run_step "Go system E2E" go test -tags e2e -count=1 ./internal/e2e/... ./internal/tui ./pkg/sdk
if [ "$GO_ONLY" -eq 0 ]; then
  run_npm_step "Desktop frontend build" "pkg/desktop/frontend" build
fi
run_desktop_go

if [ "$GO_ONLY" -eq 0 ]; then
  run_npm_step "Shared chat UI unit" "pkg/chat-ui" test
  run_npm_step "Shared chat UI E2E" "pkg/chat-ui" test:e2e

  run_npm_step "Desktop frontend typecheck" "pkg/desktop/frontend" typecheck
  run_npm_step "Desktop frontend unit" "pkg/desktop/frontend" test
  run_npm_step "Desktop frontend E2E" "pkg/desktop/frontend" test:e2e

  run_npm_unit_step "VS Code unit" "pkg/vscode" test:unit
  run_npm_step "VS Code E2E" "pkg/vscode" test:e2e

  if [ "$SKIP_INTELLIJ" -eq 0 ]; then
    run_step "IntelliJ E2E" bash -c 'cd "$0" && ./gradlew e2eTest --console=plain' "$REPO_ROOT/pkg/intellij"
  else
    echo
    echo "==> IntelliJ E2E (skipped)"
  fi
fi

echo
echo "=== E2E Summary ==="
i=0
while [ "$i" -lt "${#STEP_NAMES[@]}" ]; do
  printf '%-34s %s\n' "${STEP_NAMES[$i]}" "${STEP_STATUS[$i]}"
  i=$((i + 1))
done

if [ "$FAILED" -ne 0 ]; then
  exit 1
fi
exit 0
