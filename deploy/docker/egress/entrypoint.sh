#!/bin/sh
# Egress proxy / relay entrypoint (ADR-0020).
#   egress-entrypoint proxy                       Squid on :3128; allow-list from EGRESS_ALLOW (comma separated host:port)
#                                                 plus the model endpoint when EGRESS_MODEL_PROVIDER is set.
#   egress-entrypoint relay LISTEN=HOST:PORT ...  one socat relay per pair
# Anything not allowed is denied (http_access deny all): fail closed.
set -eu

die() { echo "egress: $*" >&2; exit 1; }

# OLLAMA_HOST (http://host:port) -> host:port
ollama_target() {
  u=${OLLAMA_HOST:-http://host.docker.internal:11434}
  scheme=${u%%://*}; rest=${u#*://}; rest=${rest%%/*}
  case "$rest" in
    *:*) ;;
    *) if [ "$scheme" = https ]; then rest="$rest:443"; else rest="$rest:11434"; fi ;;
  esac
  echo "$rest"
}

case "${1:-proxy}" in
relay)
  shift
  [ $# -gt 0 ] || die "relay needs LISTEN=HOST:PORT pairs"
  for pair in "$@"; do
    case "$pair" in
      [0-9]*=*:[0-9]*) ;;
      *) die "invalid relay '$pair'" ;;
    esac
  done
  # all but the last in the background, the last one as PID 1's exec
  n=$#; i=0
  for pair in "$@"; do
    i=$((i + 1))
    if [ "$i" -lt "$n" ]; then
      socat "TCP-LISTEN:${pair%%=*},fork,reuseaddr" "TCP:${pair#*=}" &
    else
      exec socat "TCP-LISTEN:${pair%%=*},fork,reuseaddr" "TCP:${pair#*=}"
    fi
  done
  ;;
proxy)
  allow=$(echo "${EGRESS_ALLOW:-}" | tr ',' ' ')
  case "${EGRESS_MODEL_PROVIDER:-}" in
    ollama) allow="$allow $(ollama_target)" ;;
    anthropic) allow="$allow api.anthropic.com:443" ;;
  esac
  conf=/tmp/squid.conf
  cat >"$conf" <<CONF
http_port 3128
pid_filename none
coredump_dir /tmp
cache deny all
access_log stdio:/proc/self/fd/1
cache_log /proc/self/fd/2
visible_hostname egress
dns_v4_first on
via off
forwarded_for delete
shutdown_lifetime 1 seconds
connect_timeout 30 seconds
read_timeout 45 minutes
http_access deny manager
CONF
  i=0
  for e in $allow; do
    case "$e" in
      *[!A-Za-z0-9.:_-]*) die "invalid allow-list entry '$e'" ;;
    esac
    h=${e%:*}; p=${e##*:}
    [ -n "$h" ] && [ "$h" != "$e" ] || die "entry '$e' must be host:port"
    case "$p" in ""|*[!0-9]*) die "invalid port in '$e'" ;; esac
    i=$((i + 1))
    case "$h" in
      *[!0-9.]*) kind=dstdomain ;;
      *) kind=dst ;;
    esac
    printf 'acl h%s %s %s\nacl p%s port %s\nhttp_access allow h%s p%s\n' "$i" "$kind" "$h" "$i" "$p" "$i" "$i" >>"$conf"
    echo "egress: allow $h:$p" >&2
  done
  echo "http_access deny all" >>"$conf"
  [ "$i" -gt 0 ] || echo "egress: empty allow-list: everything is denied" >&2
  squid -k parse -f "$conf" >/dev/null 2>&1 || { squid -k parse -f "$conf" >&2 || true; die "squid config invalid"; }
  exec squid -N -f "$conf"
  ;;
*) die "unknown mode '$1' (proxy|relay)" ;;
esac
