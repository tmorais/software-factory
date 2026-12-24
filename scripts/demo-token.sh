#!/usr/bin/env bash
# Owner credentials for a local stack (spec 320). The token stays in a private git-ignored file or the Keychain;
# it travels on stdin only, never on a command line, and no container is given it.
#
#   demo-token.sh digest   print the configured owner digest; with none, the stack's throwaway token's (created once)
#   demo-token.sh header   print the Authorization header, for `curl -H @-`; KEYCHAIN=<item> reads a macOS Keychain item
#   demo-token.sh remove   delete the throwaway token
set -euo pipefail
file=${DEMO_TOKEN_FILE:-deploy/local/.demo-token}
env_file=${DEMO_ENV_FILE:-deploy/local/.env}

case "${1:-}" in
  digest)
    digest=${FACTORY_DECISION_OWNER_SHA256:-}
    if [ -z "$digest" ] && [ -f "$env_file" ]; then
      digest=$(sed -n 's/^FACTORY_DECISION_OWNER_SHA256=//p' "$env_file" | tail -1 | tr -d "\"' \r")
    fi
    if [ -n "$digest" ]; then
      rm -f "$file" # a throwaway token would not match
    else
      [ -s "$file" ] || (umask 077; openssl rand -hex 32 >"$file")
      digest=$(printf '%s' "$(cat "$file")" | openssl dgst -sha256 -r | cut -d' ' -f1)
    fi
    echo "$digest"
    ;;
  header)
    if [ -n "${KEYCHAIN:-}" ]; then
      token=$(security find-generic-password -s "$KEYCHAIN" -w)
    elif [ -s "$file" ]; then
      token=$(cat "$file")
    else
      echo "demo-token: no throwaway token for this stack: start it with make up-app, or pass KEYCHAIN=<item>" >&2
      exit 1
    fi
    printf 'Authorization: Bearer %s\n' "$token"
    ;;
  remove) rm -f "$file" ;;
  *) echo "usage: demo-token.sh digest|header|remove" >&2; exit 64 ;;
esac
