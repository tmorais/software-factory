#!/usr/bin/env bash
# Proves that containers and image builds cannot resolve AWS hosts and still resolve the hosts they need (ADR-0014).
# Run after scripts/ci-block-aws.sh, and again after selecting another buildx builder.
set -euo pipefail
# Same digest as deploy/docker/console.Dockerfile.
image=alpine:3.25.0@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc

dir=$(mktemp -d)
net=ci-aws-check-$$
trap 'docker network rm "$net" >/dev/null 2>&1 || true; rm -rf "$dir"' EXIT

cat >"$dir/probe.sh" <<'PROBE'
timeout 15 nc -z -w 8 github.com 443 || { echo "FAIL: github.com:443 must stay reachable"; exit 1; }
for h in sts.amazonaws.com bedrock-runtime.us-east-1.amazonaws.com; do
  if timeout 15 nc -z -w 8 "$h" 443; then echo "FAIL: $h is reachable"; exit 1; fi
  echo "ok: $h blocked"
done
PROBE
printf 'FROM %s\nCOPY probe.sh /probe.sh\nRUN sh /probe.sh\n' "$image" >"$dir/Dockerfile"

echo "== container, default network"
docker run --rm -i "$image" sh <"$dir/probe.sh"
echo "== container, user-defined network"
docker network create "$net" >/dev/null
docker run --rm -i --network "$net" "$image" sh <"$dir/probe.sh"
echo "== image build, current builder"
docker buildx build --no-cache --progress=plain "$dir"
