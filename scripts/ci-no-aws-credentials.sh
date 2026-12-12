#!/usr/bin/env bash
# Fails when any AWS credential or config is present (ADR-0014 fitness function).
# Run in CI before the test steps; safe to run locally.
set -euo pipefail
fail=0
# AWS_EC2_METADATA_DISABLED=true is the one AWS_* variable CI sets itself, to keep SDKs off IMDS.
while IFS='=' read -r name _; do
  case "$name" in
    AWS_EC2_METADATA_DISABLED) ;;
    AWS_*) echo "FAIL: $name is set"; fail=1 ;;
  esac
done < <(env)
for d in "$HOME/.aws" /root/.aws; do
  if [ -e "$d" ]; then echo "FAIL: $d exists"; fail=1; fi
done
[ "$fail" = 0 ] && echo "ok: no AWS credentials or ~/.aws present"
exit "$fail"
