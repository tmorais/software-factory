#!/usr/bin/env bash
# Bounded, opt-in demo traffic for the Factory Console (spec 93, issue #93).
#
#   console-demo.sh check                      preflight only; submits nothing
#   console-demo.sh start                      run factoryd pinned to simulated adapters (foreground; Ctrl-C stops it)
#   console-demo.sh submit [N]                 submit N (1..4, default 2) fresh demo orders, then exit
#   console-demo.sh decide <id> approve|reject answer one demo order that is awaiting-human
#
# Nothing here loops, runs in the background or approves by itself: a waiting order stays waiting until an
# operator runs `decide`. Demo orders use ids wo-<year>-98NNNN so they are recognisable and never reuse an id.
set -euo pipefail

API="${DEMO_API:-http://127.0.0.1:8080}"
GUARD_PORTS="${DEMO_GUARD_PORTS-8090 8091 8092}" # agent, ci-runner, frontier: a real-capable worker may share the task queue
MAX=4
TEMPLATES=(examples/workorders/dependency-upgrade.json examples/workorders/feature-with-aidlc-intent.json)
CRED_VARS=(GITHUB_TOKEN GH_TOKEN GITHUB_APP_PRIVATE_KEY ANTHROPIC_API_KEY OPENAI_API_KEY AWS_ACCESS_KEY_ID AWS_SESSION_TOKEN AWS_PROFILE FACTORY_FRONTIER_API_KEY)

die() { echo "console-demo: refused: $*" >&2; exit 2; }

preflight() {
  case "$API" in
    http://127.0.0.1|http://127.0.0.1:*|http://localhost|http://localhost:*|http://\[::1\]|http://\[::1\]:*) ;;
    *) die "DEMO_API must be plain-http loopback (127.0.0.1, localhost or [::1]), got '$API'" ;;
  esac
  for v in "${CRED_VARS[@]}"; do
    [ -z "${!v:-}" ] || die "$v is set; the demo runs with no credentials (unset it in this shell)"
  done
  for p in $GUARD_PORTS; do
    if (exec 3<>"/dev/tcp/127.0.0.1/$p") 2>/dev/null; then
      die "something listens on 127.0.0.1:$p (agent, CI or frontier from 'make up-app'); stop it so only simulated adapters can take demo orders"
    fi
  done
}

# free_id prints the next unused demo id, or fails if the 98NNNN block is full.
free_id() {
  local year n code
  year=$(date +%Y)
  for ((n = 980001; n <= 989999; n++)); do
    code=$(curl -s -o /dev/null -w '%{http_code}' "$API/v1/workorders/wo-$year-$n") || die "API unreachable at $API (run 'make up' and '$0 start')"
    case "$code" in
      404) echo "wo-$year-$n"; return ;;
      200) ;;
      *) die "unexpected HTTP $code probing $API" ;;
    esac
  done
  die "demo id block 98NNNN is full"
}

is_demo_id() { [[ "$1" =~ ^wo-[0-9]{4}-98[0-9]{4}$ ]]; }

case "${1:-}" in
  check)
    preflight
    echo "console-demo: preflight ok ($API)"
    ;;
  start)
    preflight
    # env -i: the worker inherits no credentials. Adapters are pinned on the command line, not read from env.
    exec env -i PATH="$PATH" HOME="$HOME" go run ./cmd/factoryd -addr 127.0.0.1:8080 \
      -agent=fake -ci=fake -risk=fake -lander=fake -policy=legacy -fake-ci-fail-first=1 \
      -store=postgres -audit=postgres
    ;;
  submit)
    n="${2:-2}"
    [[ "$n" =~ ^[0-9]+$ ]] && [ "$n" -ge 1 ] && [ "$n" -le "$MAX" ] || die "count must be 1..$MAX"
    preflight
    for ((i = 0; i < n; i++)); do
      tpl="${TEMPLATES[$((i % ${#TEMPLATES[@]}))]}"
      id=$(free_id)
      sed -E "s/\"id\": *\"wo-[0-9]{4}-[0-9]{6}\"/\"id\": \"$id\"/" "$tpl" |
        curl -sf -XPOST "$API/v1/workorders" -H 'content-type: application/json' --data @- >/dev/null ||
        die "submit of $id failed; stopping at $i of $n"
      echo "submitted $id ($(basename "$tpl" .json)) SIMULATED"
    done
    cat <<EOF
Submitted $n order(s); nothing more will be sent. Watch http://127.0.0.1:8088/ (read-only Console).
A2 orders wait for you: $0 decide <id> approve|reject
Stop: Ctrl-C the '$0 start' terminal (or 'make down'). Orders and audit rows stay; ids are never reused.
The first CI failure (Auto-Fix) only happens in a freshly started worker; restart 'start' to see it again.
EOF
    ;;
  decide)
    id="${2:-}"; verdict="${3:-}"
    is_demo_id "$id" || die "only demo ids (wo-YYYY-98NNNN) can be decided here"
    case "$verdict" in approve) ok=true ;; reject) ok=false ;; *) die "usage: decide <id> approve|reject" ;; esac
    preflight
    status=$(curl -sf "$API/v1/workorders/$id" | jq -r .status) || die "cannot read $id"
    [ "$status" = awaiting-human ] || die "$id is '$status', not awaiting-human"
    curl -sf -XPOST "$API/v1/workorders/$id/decision" -H 'content-type: application/json' \
      --data "{\"approve\":$ok,\"by\":\"demo-operator\",\"reason\":\"console demo\"}" >/dev/null || die "decision for $id failed"
    echo "$id: $verdict sent"
    ;;
  *)
    sed -n 2,9p "$0" | sed 's/^# \{0,1\}//'
    exit 64
    ;;
esac
