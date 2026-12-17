#!/usr/bin/env bash
# Operator-only deterministic checks for the opt-in Orca Console pilot.
set -euo pipefail

root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)
cd "$root"
fixture=console/test/format.test.mjs
test -f "$fixture" || { printf '%s\n' "Missing fixture: $fixture" >&2; exit 1; }

before=$(shasum -a 256 "$fixture")
printf 'Base commit: %s\n' "$(git rev-parse HEAD)"
printf 'Fixture SHA256: %s\n' "${before%% *}"

node --check "$fixture"
(
  cd console
  npm ci --offline --ignore-scripts --no-audit --no-fund
  npm test
)
after=$(shasum -a 256 "$fixture")
test "$before" = "$after" || { printf '%s\n' "Fixture changed during verification." >&2; exit 1; }
