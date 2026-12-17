#!/usr/bin/env bash
# Per-PR throwaway Postgres for reviewer runs (ADR-0022, spec 59).
#   reviewer-pg.sh port  <N>   print the host port: 55000 + (N % 1000)
#   reviewer-pg.sh start <N>   start container rv-pg-<N> on that port; fail clearly if the port or name is taken
#   reviewer-pg.sh stop  <N>   stop rv-pg-<N> only if this script started it (label sf.reviewer-pg=<N>)
# It never stops a container it did not start, and it prints host:port only, never a DSN.
# DOCKER overrides the docker binary (tests).
set -euo pipefail

cmd="${1:-}"
n="${2:-}"
if [[ -z "$cmd" || ! "$n" =~ ^[0-9]+$ ]]; then
  echo "usage: reviewer-pg.sh port|start|stop <pr-number>" >&2
  exit 2
fi
docker="${DOCKER:-docker}"
port=$((55000 + 10#$n % 1000))
name="rv-pg-$n"

case "$cmd" in
  port)
    echo "$port"
    ;;
  start)
    if "$docker" ps -a --format '{{.Names}}' | grep -qx "$name"; then
      echo "reviewer-pg: container $name already exists; not touching it" >&2
      exit 3
    fi
    if "$docker" ps --format '{{.Ports}}' | grep -q ":$port->" || (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then
      echo "reviewer-pg: 127.0.0.1:$port is busy (PR $n); not stopping anything. Free it or review later." >&2
      exit 3
    fi
    "$docker" run -d --rm --name "$name" --label "sf.reviewer-pg=$n" \
      -e POSTGRES_USER=factory -e POSTGRES_PASSWORD=factory -e POSTGRES_DB=factory \
      -p "127.0.0.1:$port:5432" postgres:17-alpine >/dev/null
    for _ in $(seq 1 60); do
      if "$docker" exec "$name" pg_isready -U factory >/dev/null 2>&1; then
        echo "reviewer-pg: $name ready at 127.0.0.1:$port"
        exit 0
      fi
      sleep 1
    done
    echo "reviewer-pg: $name not ready after 60s" >&2
    exit 4
    ;;
  stop)
    id="$("$docker" ps -q --filter "name=^$name\$" --filter "label=sf.reviewer-pg=$n")"
    if [[ -n "$id" ]]; then
      "$docker" stop "$id" >/dev/null
    fi
    echo "reviewer-pg: $name stopped if it was ours"
    ;;
  *)
    echo "usage: reviewer-pg.sh port|start|stop <pr-number>" >&2
    exit 2
    ;;
esac
