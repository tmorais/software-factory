#!/usr/bin/env bash
# The token factoryd presents to the agent and frontier of a local stack (spec 298). One per stack, in a private
# git-ignored file; the agent services are only ever given its SHA-256. `make` captures the output, nothing logs it.
#
#   agent-token.sh token    print the stack's token (created once)
#   agent-token.sh digest   print its SHA-256
#   agent-token.sh remove   delete it
set -euo pipefail
file=${AGENT_TOKEN_FILE:-deploy/local/.agent-token}

token() {
  [ -s "$file" ] || (umask 077; openssl rand -hex 32 >"$file")
  cat "$file"
}

case "${1:-}" in
  token) token ;;
  digest) value=$(token); printf '%s' "$value" | openssl dgst -sha256 -r | cut -d' ' -f1 ;;
  remove) rm -f "$file" ;;
  *) echo "usage: agent-token.sh token|digest|remove" >&2; exit 64 ;;
esac
