#!/usr/bin/env bash
# Appends a database key for the feedback inbox (spec 278) to the given env file when it has none.
# Generated per machine, never printed, never committed.
set -euo pipefail
env_file=$1
umask 077
add() {
  grep -q "^$1=." "$env_file" || printf '%s=%s\n' "$1" "$2" >>"$env_file"
}
# Make sure an existing file ends with a newline before appending.
[ -z "$(tail -c1 "$env_file")" ] || echo >>"$env_file"
add FACTORY_INTAKE_DB_KEY_ID "AKIA$(openssl rand -hex 8 | tr a-f A-F)"
add FACTORY_INTAKE_DB_SECRET "$(openssl rand -hex 32)"
