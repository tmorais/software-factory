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
  # A plain-HTTP Ollama is filtered by method and path (spec 298); HTTPS can only be tunnelled, by host and port.
  ollama=
  case "${EGRESS_MODEL_PROVIDER:-}" in
    ollama)
      case "${OLLAMA_HOST:-http://host.docker.internal:11434}" in
        https://*) allow="$allow $(ollama_target)" ;;
        *) ollama=$(ollama_target) ;;
      esac ;;
    anthropic) [ -n "${EGRESS_MODEL_VIA_GATEWAY:-}" ] || allow="$allow api.anthropic.com:443" ;;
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
  # host:port -> h, p and the squid ACL type for h
  split_entry() {
    case "$1" in
      *[!A-Za-z0-9.:_-]*) die "invalid allow-list entry '$1'" ;;
    esac
    h=${1%:*}; p=${1##*:}
    [ -n "$h" ] && [ "$h" != "$1" ] || die "entry '$1' must be host:port"
    case "$p" in ""|*[!0-9]*) die "invalid port in '$1'" ;; esac
    case "$h" in
      *[!0-9.]*) kind=dstdomain ;;
      *) kind=dst ;;
    esac
  }
  i=0
  for e in $allow; do
    split_entry "$e"
    i=$((i + 1))
    printf 'acl h%s %s %s\nacl p%s port %s\nhttp_access allow h%s p%s\n' "$i" "$kind" "$h" "$i" "$p" "$i" "$i" >>"$conf"
    echo "egress: allow $h:$p" >&2
  done
  if [ -n "$ollama" ]; then
    split_entry "$ollama"
    i=$((i + 1))
    cat >>"$conf" <<CONF
acl ollama_host $kind $h
acl ollama_port port $p
acl ollama_post method POST
acl ollama_get method GET
acl ollama_chat urlpath_regex ^/api/chat\$
acl ollama_list urlpath_regex ^/api/(tags|version)\$
http_access allow ollama_host ollama_port ollama_post ollama_chat
http_access allow ollama_host ollama_port ollama_get ollama_list
CONF
    echo "egress: allow $h:$p POST /api/chat, GET /api/tags and /api/version" >&2
  fi
  echo "http_access deny all" >>"$conf"
  [ "$i" -gt 0 ] || echo "egress: empty allow-list: everything is denied" >&2
  squid -k parse -f "$conf" >/dev/null 2>&1 || { squid -k parse -f "$conf" >&2 || true; die "squid config invalid"; }
  exec squid -N -f "$conf"
  ;;
*) die "unknown mode '$1' (proxy|relay)" ;;
esac
