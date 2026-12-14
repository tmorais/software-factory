#!/usr/bin/env bash
# Spec 62 image test: build ci-runner-selfhost and run `make verify` in it the way compose runs ci-runner:
# no network, read-only rootfs, all capabilities dropped, non-root, tmpfs /tmp and /ci, and a tree with no .git.
# Covers S62-1 (green path), S62-2 (no network), S62-3 (no .git), S62-5 (twice, same result), S62-6 (read-only, non-root).
#   make test-verify-image            builds the image, then runs the checks
#   IMAGE=<ref> SKIP_BUILD=1 ...      reuse an image
set -euo pipefail
cd "$(dirname "$0")/.."

IMAGE=${IMAGE:-software-factory/ci-runner-selfhost:local}
if [ -z "${SKIP_BUILD:-}" ]; then
  docker build -q --target ci-runner-selfhost -t "$IMAGE" -f deploy/docker/agent.Dockerfile . >/dev/null
fi

# Same constraints as the compose ci-runner service, plus --network none (compose uses an internal network).
# /tmp stays noexec as in the default ci-runner (ADR-0020); `go test` runs its binaries from /gotmp, the exec tmpfs
# that deploy/local/docker-compose.selfhost.yml adds for this target only. The root filesystem stays read-only.
RUN=(docker run --rm -i --network none --read-only --cap-drop ALL --security-opt no-new-privileges:true
  --pids-limit 512 --memory 2g -e HOME=/tmp
  --tmpfs /tmp --tmpfs /gotmp:exec,nosuid,nodev,size=1g
  --tmpfs /ci:rw,exec,nosuid,nodev,uid=10001,gid=10001,size=1g)

# The tree as cicontainer checks it out: files only, no .git.
tree() { git ls-files -z --cached --others --exclude-standard --deduplicate | COPYFILE_DISABLE=1 tar -c --null -T - -f -; }

verify_once() { # prints the command output; exit status is verify's
  tree | "${RUN[@]}" --entrypoint sh "$IMAGE" -c \
    'set -e; mkdir /ci/wo-1 && tar -x -C /ci/wo-1 && cd /ci/wo-1 && test ! -e .git && echo "NO_GIT_OK" && exec make verify'
}

echo "== S62-6: non-root, read-only rootfs"
"${RUN[@]}" --entrypoint sh "$IMAGE" -c 'test "$(id -u)" != 0 && ! touch /rootfs-write 2>/dev/null && go version && python --version'

echo "== S62-1, S62-2, S62-3: make verify, no network, no .git"
out1=$(verify_once 2>&1) || { echo "$out1" | tail -40; echo "FAIL: make verify exited non-zero"; exit 1; }
echo "$out1" | grep -q NO_GIT_OK || { echo "FAIL: tree had .git"; exit 1; }

echo "== S62-1: a failure makes verify non-zero (gofmt violation)"
if tree | "${RUN[@]}" --entrypoint sh "$IMAGE" -c \
  'set -e; mkdir /ci/wo-2 && tar -x -C /ci/wo-2 && cd /ci/wo-2 && printf "package x\nfunc  F(){}\n" > internal/zz_bad.go && make verify' >/dev/null 2>&1; then
  echo "FAIL: make verify passed with a gofmt violation"; exit 1
fi

echo "== S62-5: second run, same result"
out2=$(verify_once 2>&1) || { echo "$out2" | tail -40; echo "FAIL: second run failed"; exit 1; }
summary() { { grep -E '^(ok|\?|FAIL)[[:space:]]' <<<"$1" | awk '{print $1, $2}' | sort; grep -Eo '^[0-9]+ passed' <<<"$1"; }; }
if [ "$(summary "$out1")" != "$(summary "$out2")" ]; then
  echo "FAIL: runs differ"; diff <(summary "$out1") <(summary "$out2") || true; exit 1
fi
test -n "$(summary "$out1")" || { echo "FAIL: empty summary"; exit 1; }
echo "$(summary "$out1" | grep -c '^ok') Go packages ok, $(summary "$out1" | grep passed)"
echo "PASS"
