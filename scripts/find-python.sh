#!/usr/bin/env bash
# Print the path of the newest Python >= 3.12 on PATH (or $PYTHON if set). Exit 1 if none.
set -u
for c in ${PYTHON:-} python3.14 python3.13 python3.12 python3; do
  [ -n "$c" ] || continue
  p="$(command -v "$c" 2>/dev/null)" || continue
  if "$p" -c 'import sys; sys.exit(0 if sys.version_info >= (3, 12) else 1)' 2>/dev/null; then
    echo "$p"; exit 0
  fi
done
exit 1
