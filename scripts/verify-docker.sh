#!/usr/bin/env bash
# Verify the docker transport against a real daemon.
#
# The unit tests cover argv construction with a fake `docker` binary, so they
# run anywhere. This script is the part they cannot reach: an actual daemon,
# a real container, state persisting between exec calls, and cleanup.
#
#   ./scripts/verify-docker.sh              # uses busybox (tiny, ~4MB)
#   ./scripts/verify-docker.sh alpine:3.20  # any image with sh
#
# Exits non-zero on the first failed check. Requires: docker, xgo.

set -uo pipefail

IMAGE="${1:-busybox:latest}"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WORKDIR="$(mktemp -d)"
BIN="$WORKDIR/heron"
FAILS=0
CONTAINER=""

pass() { printf '  \033[32mok\033[0m   %s\n' "$1"; }
fail() { printf '  \033[31mFAIL\033[0m %s\n' "$1"; FAILS=$((FAILS + 1)); }

cleanup() {
  rm -rf "$REPO_ROOT/.verify-docker-driver"
  if [[ -n "$CONTAINER" ]]; then
    docker rm -f "$CONTAINER" >/dev/null 2>&1 || true
  fi
  rm -rf "$WORKDIR"
}
trap cleanup EXIT

echo "== prerequisites =="
if ! command -v docker >/dev/null 2>&1; then
  echo "docker not found in PATH" >&2
  exit 2
fi
if ! docker info >/dev/null 2>&1; then
  echo "docker daemon is not reachable (start Docker Desktop or colima first)" >&2
  exit 2
fi
pass "docker daemon reachable"

if ! command -v xgo >/dev/null 2>&1; then
  echo "xgo not found in PATH" >&2
  exit 2
fi
pass "xgo present"

echo
echo "== build =="
if ! (cd "$REPO_ROOT" && find . -name xgo_autogen.go -delete && xgo build -o "$BIN" ./cmd/heron >/dev/null 2>&1); then
  echo "build failed; run 'xgo go ./...' in $REPO_ROOT to see why" >&2
  exit 2
fi
pass "binary built"

echo
echo "== image =="
if ! docker image inspect "$IMAGE" >/dev/null 2>&1; then
  echo "  pulling $IMAGE (first run may take a minute)"
  if ! docker pull "$IMAGE" >/dev/null 2>&1; then
    echo "  could not pull $IMAGE" >&2
    exit 2
  fi
fi
pass "$IMAGE available"

# ---------------------------------------------------------------------------
# A tiny driver that exercises env.Docker directly, so the checks do not depend
# on a model or the agent loop. It lives INSIDE the module (not in a temp dir),
# because an out-of-tree module would need its own go.sum for heron's deps.
# ---------------------------------------------------------------------------
DRIVER="$REPO_ROOT/.verify-docker-driver"
rm -rf "$DRIVER"
mkdir -p "$DRIVER"
cat > "$DRIVER/main.xgo" <<'EOF'
import "fmt"
import "os"
import "strings"
import "time"
import "github.com/eomecon/heron/internal/env"

func check(name string, ok bool, detail string) {
	if ok {
		fmt.Println("PASS " + name)
	} else {
		fmt.Println("FAIL " + name + ": " + detail)
	}
}

image := os.Args[1]

d, err := env.NewDocker(env.Docker{
	Image:       image,
	Cwd:         "/",
	Timeout:     20 * time.Second,
	Interpreter: []string{"sh", "-c"},
})
if err != nil {
	fmt.Println("FAIL start: " + err.Error())
	os.Exit(1)
}
defer d.Close()

check("container started", d.ContainerID != "", "empty container id")
fmt.Println("CONTAINER=" + d.ContainerID)

out := d.Execute(map[string]any{"command": "echo hello-from-container"})
check("exec output", strings.Contains(out.Output, "hello-from-container"), out.Output)
check("exec returncode 0", out.Returncode == 0, fmt.Sprintf("%d", out.Returncode))

out = d.Execute(map[string]any{"command": "echo boom >&2; exit 9"})
check("exit code propagates", out.Returncode == 9, fmt.Sprintf("%d", out.Returncode))
check("stderr captured", strings.Contains(out.Output, "boom"), out.Output)

// State must survive between exec calls, or the agent cannot edit files.
d.Execute(map[string]any{"command": "echo persisted > /tmp/heron-state"})
out = d.Execute(map[string]any{"command": "cat /tmp/heron-state"})
check("state persists across exec", strings.Contains(out.Output, "persisted"), out.Output)

// Same for a file, which is what the agent relies on when it writes a patch
// in one step and submits it in the next.
d.Execute(map[string]any{"command": "echo a > /tmp/patch.txt"})
out = d.Execute(map[string]any{"command": "cat /tmp/patch.txt"})
check("file edits persist", strings.Contains(out.Output, "a"), out.Output)

// The submission marker path: one command whose first line is the marker.
out = d.Execute(map[string]any{"command": "echo COMPLETE_TASK_AND_SUBMIT_FINAL_OUTPUT; echo body"})
sub, done := env.CheckFinished(out)
check("submission detected", done && strings.TrimSpace(sub) == "body", sub)

// Working directory is honored.
out = d.Execute(map[string]any{"command": "pwd"})
check("cwd is /", strings.TrimSpace(out.Output) == "/", out.Output)
EOF

echo
echo "== driver (real container) =="
if ! (cd "$REPO_ROOT" && unset GOROOT && xgo go ./.verify-docker-driver >/dev/null 2>&1); then
  echo "  driver failed to compile" >&2
  (cd "$REPO_ROOT" && unset GOROOT && xgo go ./.verify-docker-driver 2>&1 | head -20)
  exit 2
fi
OUTPUT="$(cd "$REPO_ROOT" && unset GOROOT && xgo run ./.verify-docker-driver "$IMAGE" 2>&1)"
echo "$OUTPUT" | sed 's/^/  /'

while IFS= read -r line; do
  case "$line" in
    PASS*) pass "${line#PASS }" ;;
    FAIL*) fail "${line#FAIL }" ;;
    CONTAINER=*) CONTAINER="${line#CONTAINER=}" ;;
  esac
done <<< "$OUTPUT"

echo
echo "== cleanup =="
if [[ -n "$CONTAINER" ]]; then
  if docker ps --format '{{.ID}}' | grep -q "^${CONTAINER:0:12}"; then
    fail "container $CONTAINER still running after Close()"
  else
    pass "container removed"
  fi
else
  fail "no container id was reported"
fi

echo
if [[ "$FAILS" -eq 0 ]]; then
  echo "all docker checks passed"
  exit 0
fi
echo "$FAILS check(s) failed"
exit 1
