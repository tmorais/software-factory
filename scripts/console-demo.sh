#!/usr/bin/env bash
# Bounded, opt-in demo traffic for the Factory Console (spec 93, issue #93).
#
#   console-demo.sh plan                       print the private stack this demo owns; touches nothing
#   console-demo.sh start                      create the private stack + live v1 Console, run the pinned worker (foreground; Ctrl-C removes it)
#   console-demo.sh submit [N]                 submit N (1..4, default 2) fresh demo orders, then exit
#   console-demo.sh decide <id> approve|reject answer one demo order that is awaiting-human
#   console-demo.sh caddyfile                  print the Console Caddyfile used for the demo (the shipped one, demo upstream)
#
# The demo owns its own Postgres, Temporal, flagd and factoryd on loopback ports that differ from `make up`
# (nothing of the shared stack is read, written or stopped). It never loops, runs in the background or approves
# by itself. Demo orders use ids wo-<year>-98NNNN and ids are never reused inside one stack.
# The live v1 Console (issues #99, spec 99) is the standalone Console image on 127.0.0.1:18088, read-only,
# proxying only to this demo's worker; the shared Console on 8088 is never redirected.
set -euo pipefail

PFX=sf-console-demo
LABEL=sf.console-demo
# Fixed demo ports. None may equal a `make up` / `make up-app` port.
P_API=18080 P_PG=15432 P_TEMPORAL=17233 P_UI=18233 P_FLAGD=18013 P_CONSOLE=18088
CONSOLE_IMAGE=sf-console-demo/console:local
SHARED_PORTS="5432 7233 8013 8080 8088 8090 8091 8092 8233"
API="${DEMO_API:-http://127.0.0.1:$P_API}"
STATE_DIR="${DEMO_STATE_DIR:-${TMPDIR:-/tmp}/$PFX-state}"
MAX=4
TEMPLATES=(examples/workorders/dependency-upgrade.json examples/workorders/feature-with-aidlc-intent.json)
CRED_VARS=(GITHUB_TOKEN GH_TOKEN GITHUB_APP_PRIVATE_KEY ANTHROPIC_API_KEY OPENAI_API_KEY AWS_ACCESS_KEY_ID AWS_SESSION_TOKEN AWS_PROFILE FACTORY_FRONTIER_API_KEY)
PG_DSN="postgres://factory:factory@127.0.0.1:$P_PG/factory_demo?sslmode=disable"
FACTORYD_FLAGS=(-addr "127.0.0.1:$P_API" -temporal "127.0.0.1:$P_TEMPORAL" -namespace default
  -flagd-host 127.0.0.1 -flagd-port "$P_FLAGD" -temporal-ui "http://127.0.0.1:$P_UI" -pg-dsn "$PG_DSN"
  -agent=fake -ci=fake -risk=fake -lander=fake -policy=legacy -fake-ci-fail-first=1 -store=postgres -audit=postgres)

die() { echo "console-demo: refused: $*" >&2; exit 2; }

# api_port validates DEMO_API strictly and prints its port: exactly http://127.0.0.1:<port> or http://[::1]:<port>.
# No hostnames (they resolve), userinfo, path, query, fragment, https or redirect-able forms.
api_port() {
  local re='^http://(127\.0\.0\.1|\[::1\]):([0-9]{1,5})$'
  [[ "$API" =~ $re ]] || die "DEMO_API must be exactly http://127.0.0.1:<port> or http://[::1]:<port>, got '$API'"
  local port=$((10#${BASH_REMATCH[2]}))
  { [ "$port" -ge 1 ] && [ "$port" -le 65535 ]; } || die "DEMO_API port out of range"
  for p in $SHARED_PORTS; do
    [ "$port" -ne "$p" ] || die "DEMO_API port $port belongs to the shared stack (make up); the demo uses $P_API"
  done
  echo "$port"
}

preflight() {
  api_port >/dev/null
  for v in "${CRED_VARS[@]}"; do
    [ -z "${!v:-}" ] || die "$v is set; the demo runs with no credentials (unset it in this shell)"
  done
}

port_busy() { (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null; }

# curl never follows redirects or proxies: the destination is exactly $API.
http() { curl -s --noproxy '*' --max-time 10 "$@"; }

# The demo stack has its own throwaway owner token, whatever this shell or deploy/local/.env configures.
demo_token() {
  FACTORY_DECISION_OWNER_SHA256= KEYCHAIN= DEMO_ENV_FILE=/dev/null DEMO_TOKEN_FILE="$STATE_DIR/token" scripts/demo-token.sh "$1"
}

# verify_stack fails closed unless the target is the demo's own, healthy stack with exactly one worker, ours.
verify_stack() {
  command -v docker >/dev/null || die "docker is required to verify the demo stack"
  local c
  for c in postgres temporal flagd console; do
    docker inspect "$PFX-$c" 2>/dev/null | jq -e --arg l "$LABEL" '.[0] |
      .State.Running == true and .Config.Labels[$l] == "1" and
      ([.HostConfig.PortBindings[]?[]?.HostIp] | length > 0 and all(. == "127.0.0.1"))' >/dev/null ||
      die "$PFX-$c is not the running, loopback-only demo container (run '$0 start' in another terminal)"
  done
  local pid port listener
  pid=$(cat "$STATE_DIR/factoryd.pid" 2>/dev/null) || die "no demo worker recorded (run '$0 start')"
  [[ "$pid" =~ ^[0-9]+$ ]] && kill -0 "$pid" 2>/dev/null || die "recorded demo worker $pid is not running"
  port=$(api_port)
  listener=$(lsof -nP -iTCP:"$port" -sTCP:LISTEN -t 2>/dev/null | sort -u | tr '\n' ' ' | sed 's/ $//') || true
  [ "$listener" = "$pid" ] || die "127.0.0.1:$port is served by '${listener:-nothing}', not the demo worker $pid"
  # Temporal is private to this demo, so the task queue must have exactly one poller identity: our worker.
  docker exec "$PFX-temporal" temporal task-queue describe --task-queue factory-playbooks --address localhost:7233 -o json 2>/dev/null |
    jq -e --arg pid "$pid" '(.pollers // []) | map(.identity) | unique | length == 1 and (.[0] | startswith($pid + "@"))' >/dev/null ||
    die "the demo task queue does not have exactly one poller (the demo worker $pid)"
}

# free_id prints the next unused demo id, or fails if the 98NNNN block is full.
free_id() {
  local year n code
  year=$(date +%Y)
  for ((n = 980001; n <= 989999; n++)); do
    code=$(http -o /dev/null -w '%{http_code}' "$API/v1/workorders/wo-$year-$n") || die "API unreachable at $API"
    case "$code" in
      404) echo "wo-$year-$n"; return ;;
      200) ;;
      *) die "unexpected HTTP $code probing $API" ;;
    esac
  done
  die "demo id block 98NNNN is full"
}

is_demo_id() { [[ "$1" =~ ^wo-[0-9]{4}-98[0-9]{4}$ ]]; }

cleanup() {
  [ ! -f "$STATE_DIR/factoryd.pid" ] || kill "$(cat "$STATE_DIR/factoryd.pid")" 2>/dev/null || true
  docker rm -f "$PFX-console" "$PFX-postgres" "$PFX-temporal" "$PFX-flagd" >/dev/null 2>&1 || true
  docker rmi "$CONSOLE_IMAGE" >/dev/null 2>&1 || true
  rm -rf "$STATE_DIR"
}

# demo_caddyfile writes the shipped Console Caddyfile with exactly one change: the factoryd upstream becomes the demo
# worker on the host. The read-only /v1 policy, SSE and static serving are the shipped ones (ADR-0015, ADR-0023).
# Inside the container the shared factoryd is "factoryd:8080"; it must never be reachable, so the name is replaced.
demo_caddyfile() {
  local src=deploy/docker/console/Caddyfile
  sed "s#reverse_proxy factoryd:8080#reverse_proxy $PFX-factoryd:$P_API#" "$src" >"$STATE_DIR/Caddyfile"
  [ "$(grep -c "reverse_proxy $PFX-factoryd:$P_API" "$STATE_DIR/Caddyfile")" = 1 ] || die "unexpected Caddyfile: upstream not found exactly once"
  ! grep -q 'factoryd:8080' "$STATE_DIR/Caddyfile" || die "unexpected Caddyfile: shared upstream remains"
}

# start_console builds the standalone Console image, runs it read-only on loopback and checks it reaches the demo
# worker through its own proxy. Any failure dies, and the EXIT trap removes everything created so far.
start_console() {
  docker build -q -f deploy/docker/console.Dockerfile -t "$CONSOLE_IMAGE" . >/dev/null || die "could not build the Console image"
  demo_caddyfile
  # host-gateway reaches a loopback-bound worker on Docker Desktop (macOS/Windows). The probe below fails closed elsewhere.
  run_container console -p "127.0.0.1:$P_CONSOLE:8080" --add-host "$PFX-factoryd:host-gateway" \
    -v "$STATE_DIR/Caddyfile:/etc/caddy/Caddyfile:ro" --read-only --tmpfs /tmp --cap-drop ALL \
    --security-opt no-new-privileges:true --pids-limit 128 --memory 128m "$CONSOLE_IMAGE"
  local i
  for i in $(seq 1 30); do
    [ "$(http -o /dev/null -w '%{http_code}' "http://127.0.0.1:$P_CONSOLE/v1/stats")" = 200 ] && return
    sleep 1
  done
  die "the demo Console on 127.0.0.1:$P_CONSOLE cannot reach the demo worker (Docker Desktop host-gateway needed); stopping"
}

run_container() { # name, extra docker args...; labelled, loopback-only, removed on stop
  local name="$1"; shift
  docker run -d --rm --name "$PFX-$name" --label "$LABEL=1" "$@" >/dev/null || die "could not start $PFX-$name"
}

case "${1:-}" in
  plan)
    preflight
    printf 'console    http://127.0.0.1:%s/ (v1, read-only, container %s-console, proxies only to the demo worker)\n' "$P_CONSOLE" "$PFX"
    printf 'api        http://127.0.0.1:%s/v1/system\npostgres   127.0.0.1:%s (database factory_demo, container %s-postgres)\n' "$P_API" "$P_PG" "$PFX"
    printf 'temporal   127.0.0.1:%s ui http://127.0.0.1:%s (container %s-temporal)\nflagd      127.0.0.1:%s (container %s-flagd)\n' "$P_TEMPORAL" "$P_UI" "$PFX" "$P_FLAGD" "$PFX"
    echo "pg-dsn     $PG_DSN"
    echo "factoryd   ${FACTORYD_FLAGS[*]}"
    echo "shared     $SHARED_PORTS (never used)"
    ;;
  caddyfile)
    mkdir -p "$STATE_DIR"
    demo_caddyfile
    cat "$STATE_DIR/Caddyfile"
    ;;
  start)
    preflight
    [ "$(api_port)" = "$P_API" ] || die "start serves the demo API on $P_API only"
    command -v docker >/dev/null || die "docker is required"
    for p in $P_API $P_PG $P_TEMPORAL $P_UI $P_FLAGD $P_CONSOLE; do
      ! port_busy "$p" || die "127.0.0.1:$p is already in use (a previous demo? stop it first); the demo will not share it"
    done
    trap cleanup EXIT INT TERM
    mkdir -p "$STATE_DIR"
    bin="$STATE_DIR/factoryd"
    go build -o "$bin" ./cmd/factoryd
    run_container postgres -p "127.0.0.1:$P_PG:5432" -e POSTGRES_USER=factory -e POSTGRES_PASSWORD=factory \
      -e POSTGRES_DB=factory_demo postgres:17-alpine
    run_container temporal -p "127.0.0.1:$P_TEMPORAL:7233" -p "127.0.0.1:$P_UI:8233" temporalio/temporal:latest \
      server start-dev --ip 0.0.0.0 --ui-port 8233
    run_container flagd -p "127.0.0.1:$P_FLAGD:8013" -v "$PWD/deploy/flags:/etc/flagd:ro" ghcr.io/open-feature/flagd:latest \
      start --uri file:/etc/flagd/factory-flags.flagd.json
    for _ in $(seq 1 60); do
      docker exec "$PFX-postgres" pg_isready -U factory -d factory_demo >/dev/null 2>&1 &&
        docker exec "$PFX-temporal" temporal operator cluster health --address localhost:7233 >/dev/null 2>&1 && break
      sleep 1
    done
    # env -i: the worker inherits no credentials. Adapters are pinned on the command line, not read from env.
    digest=$(demo_token digest)
    env -i PATH="$PATH" HOME="$HOME" FACTORY_DECISION_OWNER_SHA256="$digest" "$bin" "${FACTORYD_FLAGS[@]}" &
    echo $! >"$STATE_DIR/factoryd.pid"
    start_console
    echo "console-demo: private stack up. Console v1 http://127.0.0.1:$P_CONSOLE/  Temporal http://127.0.0.1:$P_UI/"
    echo "console-demo: Ctrl-C removes the demo containers and all demo orders."
    wait $! || true
    ;;
  submit)
    n="${2:-2}"
    [[ "$n" =~ ^[0-9]+$ ]] && [ "$n" -ge 1 ] && [ "$n" -le "$MAX" ] || die "count must be 1..$MAX"
    preflight
    verify_stack
    for ((i = 0; i < n; i++)); do
      tpl="${TEMPLATES[$((i % ${#TEMPLATES[@]}))]}"
      id=$(free_id)
      sed -E "s/\"id\": *\"wo-[0-9]{4}-[0-9]{6}\"/\"id\": \"$id\"/" "$tpl" |
        http -f -XPOST "$API/v1/workorders" -H @<(demo_token header) -H 'content-type: application/json' --data @- >/dev/null ||
        die "submit of $id failed; stopping at $i of $n"
      echo "submitted $id ($(basename "$tpl" .json)) SIMULATED"
    done
    cat <<EOF
Submitted $n order(s) to the private demo stack; nothing more will be sent. Watch http://127.0.0.1:$P_CONSOLE/ (read-only).
A2 orders wait for you: $0 decide <id> approve|reject
Stop: Ctrl-C the '$0 start' terminal. That deletes the demo database, Temporal history and orders; the shared stack is untouched.
The first CI failure (Auto-Fix) happens once per started worker; restart 'start' to see it again.
EOF
    ;;
  decide)
    id="${2:-}"; verdict="${3:-}"
    is_demo_id "$id" || die "only demo ids (wo-YYYY-98NNNN) can be decided here"
    case "$verdict" in approve) ok=true ;; reject) ok=false ;; *) die "usage: decide <id> approve|reject" ;; esac
    preflight
    verify_stack
    status=$(http -f "$API/v1/workorders/$id" | jq -r .status) || die "cannot read $id"
    [ "$status" = awaiting-human ] || die "$id is '$status', not awaiting-human"
    http -f -XPOST "$API/v1/workorders/$id/decision" -H @<(demo_token header) -H 'content-type: application/json' \
      --data "{\"approve\":$ok,\"by\":\"owner\",\"reason\":\"console demo\"}" >/dev/null || die "decision for $id failed"
    echo "$id: $verdict sent"
    ;;
  *)
    sed -n 2,6p "$0" | sed 's/^# \{0,1\}//'
    exit 64
    ;;
esac
