#!/usr/bin/env bash
# Sinkholes the AWS API endpoints in /etc/hosts and proves the block (ADR-0014). CI only: needs sudo.
# /etc/hosts has no wildcards, so we list service x region. Other AWS-hosted names (CloudFront, S3 behind
# third-party CDNs) are untouched on purpose: PyPI, Go proxy, GitHub and Docker registries keep working.
# Containers and image builds do not read the runner's /etc/hosts, so their DNS queries for any *.amazonaws.com name
# are rejected with iptables; scripts/ci-check-aws-containers.sh proves it.
set -euo pipefail
[ "${CI:-}" = "true" ] || { echo "refusing to edit /etc/hosts outside CI"; exit 2; }
services="sts bedrock bedrock-runtime bedrock-agent bedrock-agent-runtime bedrock-agentcore s3 dynamodb secretsmanager ssm kms lambda ec2 iam logs monitoring xray sqs sns ecr api.ecr eks cognito-idp sagemaker"
regions="us-east-1 us-east-2 us-west-1 us-west-2 eu-west-1 eu-west-2 eu-central-1 ap-southeast-1 ap-southeast-2 ap-northeast-1 sa-east-1 ca-central-1"
{
  echo "# --- ci-block-aws.sh (ADR-0014)"
  for h in sts iam s3 ec2 dynamodb ecr; do echo "0.0.0.0 $h.amazonaws.com"; done
  for s in $services; do
    for r in $regions; do echo "0.0.0.0 $s.$r.amazonaws.com"; done
  done
} | sudo tee -a /etc/hosts >/dev/null

# "amazonaws.com" as it appears on the wire at the end of a queried name (length-prefixed labels).
# DOCKER-USER sees queries forwarded from containers and builds. On user-defined networks Docker's embedded resolver
# asks upstream from the runner itself, as root; systemd-resolved (not root) and loopback lookups are untouched.
for proto in udp tcp; do
  for chain in "DOCKER-USER" "OUTPUT ! -o lo -m owner --uid-owner 0"; do
    # shellcheck disable=SC2086 # the chain entry is a list of arguments
    sudo iptables -I $chain -p "$proto" --dport 53 \
      -m string --algo bm --icase --hex-string '|09|amazonaws|03|com|00|' -j REJECT
  done
done

# Prove it: AWS endpoints must fail, the hosts we depend on must not.
for u in https://sts.amazonaws.com/ https://bedrock-runtime.us-east-1.amazonaws.com/ https://sts.us-east-1.amazonaws.com/; do
  if curl -sS --max-time 8 -o /dev/null "$u" 2>/dev/null; then
    echo "FAIL: $u is reachable"; exit 1
  fi
  echo "ok: $u blocked"
done
for u in https://github.com https://pypi.org/simple/ https://proxy.golang.org; do
  curl -sSf --max-time 15 -o /dev/null "$u" || { echo "FAIL: $u must stay reachable"; exit 1; }
done
echo "ok: github.com, pypi.org, proxy.golang.org still reachable"
