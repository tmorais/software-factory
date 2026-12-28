#!/usr/bin/env bash
# Spec 230 image test: build the default agent and agent-selfhost, then run the self-hosting one the way compose runs
# agent-upgrader (user, read-only rootfs, caps dropped, tmpfs /tmp and /gotmp, /workspace volume, the service's
# environment names with synthetic values) with no network, verifying a tree with no .git through the agent's own code.
#   make test-verify-agent-image          builds both images, then runs the checks
#   IMAGE=<ref> BASE_IMAGE=<ref>          tags to build (never the compose tags by default)
set -euo pipefail
cd "$(dirname "$0")/.."

IMAGE=${IMAGE:-software-factory/agent-selfhost:verify-test}
BASE_IMAGE=${BASE_IMAGE:-software-factory/agent:verify-test}
docker build -q --target agent -t "$BASE_IMAGE" -f deploy/docker/agent.Dockerfile . >/dev/null
docker build -q --target agent-selfhost -t "$IMAGE" -f deploy/docker/agent.Dockerfile . >/dev/null

fail() { echo "FAIL: $*"; exit 1; }

# The service starts with what compose sets; its verify tool passes `make verify` an allowlist of it (spec 298).
# Keep in step with the agent-upgrader service; values are synthetic (self-hosting.env.example). No HOME.
ENVS=(FACTORY_MODEL_PROVIDER=ollama FACTORY_MODEL_ID=qwen3.8:27b FACTORY_MODEL_MAX_TOKENS=8192
  FACTORY_MODEL_CONTEXT_TOKENS=16384
  OLLAMA_HOST=http://host.docker.internal:11434 ANTHROPIC_API_KEY=gateway-placeholder
  ANTHROPIC_BASE_URL=http://model-gateway:8088
  FACTORY_AGENT_TOKEN_SHA256=0000000000000000000000000000000000000000000000000000000000000000
  OTEL_EXPORTER_OTLP_ENDPOINT=http://otel-collector:4318 OTEL_SERVICE_NAME=factory-agent
  HTTP_PROXY=http://egress-agent:3128 HTTPS_PROXY=http://egress-agent:3128
  http_proxy=http://egress-agent:3128 https_proxy=http://egress-agent:3128
  NO_PROXY=model-gateway,otel-collector,localhost,127.0.0.1 no_proxy=model-gateway,otel-collector,localhost,127.0.0.1)
RUN=(docker run --init --network none --read-only --cap-drop ALL --security-opt no-new-privileges:true
  --tmpfs /tmp --tmpfs /gotmp:exec,nosuid,nodev,size=1g -v /workspace)
for e in "${ENVS[@]}"; do RUN+=(-e "$e"); done

# spec: S230-4
echo "== S230-4: the default agent has no Go and no pytest"
docker run --rm --network none --entrypoint sh "$BASE_IMAGE" -c \
  '! command -v go && ! command -v gofmt && ! test -e /usr/local/go && python -c "import importlib.util as u; assert u.find_spec(\"pytest\") is None"' ||
  fail "the default agent image has the toolchain"

# spec: S230-3
echo "== S230-3: same entrypoint, healthcheck, port, user and package names; /ping answers"
config() { docker image inspect -f '{{json .Config.Entrypoint}} {{json .Config.Healthcheck}} {{json .Config.ExposedPorts}} {{.Config.User}}' "$1"; }
# spec: S230-7
base_config=$(config "$BASE_IMAGE") || fail "cannot inspect $BASE_IMAGE"
image_config=$(config "$IMAGE") || fail "cannot inspect $IMAGE"
[ "$base_config" = "$image_config" ] || fail "image config differs: $base_config / $image_config"
[[ "$image_config" == *'10001:10001' ]] || fail "user is not 10001"
# Names only: agents dependencies are lower bounds, so versions follow each layer's build time, not the target.
# Each listing is captured on its own, so one that fails or is empty fails the check (S230-7).
packages() {
  docker run --rm --network none --entrypoint sh "$1" -ec '
    python=$(pip list --format=freeze)
    system=$(dpkg-query -W -f "\${Package}\n")
    test -n "$python"
    test -n "$system"
    echo "$python" | cut -d= -f1
    echo "$system"' | sort
}
base_packages=$(packages "$BASE_IMAGE") && [ -n "$base_packages" ] || fail "cannot list the packages of $BASE_IMAGE"
image_packages=$(packages "$IMAGE") && [ -n "$image_packages" ] || fail "cannot list the packages of $IMAGE"
missing=$(comm -23 <(echo "$base_packages") <(echo "$image_packages"))
[ -z "$missing" ] || fail "packages of the default agent missing: $missing"
cid=$("${RUN[@]}" -d "$IMAGE")
trap 'docker rm -fv "$cid" >/dev/null' EXIT
ping='import urllib.request; print(urllib.request.build_opener(urllib.request.ProxyHandler({})).open("http://127.0.0.1:8080/ping",timeout=2).status)'
for _ in $(seq 30); do
  status=$(docker exec "$cid" python -c "$ping" 2>/dev/null) && break
  sleep 1
done
[ "${status:-}" = 200 ] || { docker logs "$cid"; fail "/ping did not answer"; }

# spec: S298-9. A verification command cannot read the service process's environment.
echo "== S298-9: the service process is non-dumpable"
probe='import os
from pathlib import Path
pids = [p for p in Path("/proc").iterdir() if p.name.isdigit()
        and (p / "cmdline").read_bytes().split(b"\0")[0].endswith(b"python")
        and b"factory_agents.dependency_upgrader.local" in (p / "cmdline").read_bytes().split(b"\0")]  # not this probe
assert pids, "no service process"
for p in pids:
    try:
        (p / "environ").read_bytes()
    except PermissionError:
        continue
    raise SystemExit("readable environment: " + p.name)
print("NOT_DUMPABLE_OK")'
docker exec "$cid" python -c "$probe" | grep -q NOT_DUMPABLE_OK || fail "the service environment is readable"

# The tree as the agent's workspace holds it: files only, no .git.
tree() { git ls-files -z --cached --others --exclude-standard --deduplicate | COPYFILE_DISABLE=1 tar -c --null -T - -f -; }

# Extract into the workspace, optionally break it, then run the agent's own verify.
verify() { # $1 = none|go|python
  tree | "${RUN[@]}" --rm -i --entrypoint sh "$IMAGE" -ec '
    mkdir /workspace/wo
    tar -x -C /workspace/wo
    cd /workspace/wo
    test ! -e .git
    test "$(go env GOPROXY)" = off
    case "$1" in
      go)
        mkdir internal/verifyfailure
        printf "%s\n" "package verifyfailure" "" "import \"testing\"" "" "func TestFailure(t *testing.T) { t.Fatal(\"S230_GO_FAILURE\") }" > internal/verifyfailure/fail_test.go ;;
      python)
        echo "def test_failure(): raise AssertionError(\"S230_PYTHON_FAILURE\")" > agents/tests/test_verify_failure.py ;;
    esac
    exec python -c "
import sys
from pathlib import Path
from factory_agents.kit.workspace import Workspace
ok, tail, code = Workspace(Path(\"/workspace/wo\"), [], \"make verify\").verify_detailed()
print(tail)
sys.exit(code)
"' sh "$1" 2>&1
}

# spec: S230-1
echo "== S230-1: make verify passes, no network, no .git"
out=$(verify none) || { echo "$out"; fail "verify exited non-zero"; }

# Check the failure message too, so a container startup error cannot satisfy the assertion.
# spec: S230-2
for suite in go:S230_GO_FAILURE python:S230_PYTHON_FAILURE; do
  echo "== S230-2: failing ${suite%:*} test"
  if result=$(verify "${suite%:*}"); then fail "verify passed a failing ${suite%:*} test"; fi
  grep -q "${suite#*:}" <<<"$result" || { echo "$result"; fail "missing ${suite#*:}"; }
done
echo "PASS"
