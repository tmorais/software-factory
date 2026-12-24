#!/usr/bin/env bash
# Fails when a workflow uses an action that is not pinned to a full commit SHA with its release in a comment (P06).
# Offline and git-free: `make lint` also runs it in the sealed ci-runner image. Local `./` actions are allowed.
#   scripts/check-action-pins.sh [workflow-dir]
set -euo pipefail
dir=${1:-"$(dirname "$0")/../.github/workflows"}

shopt -s nullglob
files=("$dir"/*.yml "$dir"/*.yaml)
[ ${#files[@]} -gt 0 ] || { echo "FAIL: no workflow files in $dir"; exit 1; }

uses='^[^#]*uses["'\'']?[[:space:]]*:'
pinned=':[0-9]+:[[:space:]]*(-[[:space:]]+)?uses:[[:space:]]+(\./[^[:space:]]+([[:space:]]+#.*)?|[^@[:space:]"'\'']+@[0-9a-f]{40}[[:space:]]+#[[:space:]]+v[0-9]+\.[0-9]+\.[0-9]+)[[:space:]]*$'
bad=$(grep -nE "$uses" /dev/null "${files[@]}" | grep -vE "$pinned" || true)
[ -z "$bad" ] || { echo "FAIL: pin these to a full commit SHA with '# vX.Y.Z':"; echo "$bad"; exit 1; }
