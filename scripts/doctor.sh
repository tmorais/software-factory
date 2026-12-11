#!/usr/bin/env bash
# Check the local machine for the `local` profile (ADR-0014, docs/blueprint/platform/01-local-profile.md).
# Read-only: reports what is missing and how to fix it; installs nothing. Exit 1 if a required tool is missing.
set -uo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
ENV_FILE="$ROOT/deploy/local/.env"
fail=0

if [ -t 1 ]; then G=$'\033[32m' Y=$'\033[33m' R=$'\033[31m' N=$'\033[0m'; else G='' Y='' R='' N=''; fi
ok()   { printf '  %sok%s    %-14s %s\n' "$G" "$N" "$1" "$2"; }
warn() { printf '  %swarn%s  %-14s %s\n' "$Y" "$N" "$1" "$2"; }
bad()  { printf '  %sFAIL%s  %-14s %s\n' "$R" "$N" "$1" "$2"; fail=1; }

# version_ge A B: true if version A >= B (dotted numeric).
version_ge() { [ "$(printf '%s\n%s\n' "$2" "$1" | sort -t. -k1,1n -k2,2n -k3,3n | head -1)" = "$2" ]; }

env_get() { [ -f "$ENV_FILE" ] && sed -n "s/^$1=//p" "$ENV_FILE" | tail -1; }

echo "Required"

# Go: minimum from go.mod
go_min="$(sed -n 's/^go \([0-9.]*\)/\1/p' "$ROOT/go.mod")"
if command -v go >/dev/null; then
  v="$(go env GOVERSION | sed 's/^go//')"
  if version_ge "$v" "$go_min"; then ok go "$v (>= $go_min)"; else bad go "$v < $go_min: brew upgrade go"; fi
else bad go "missing: brew install go"; fi

# Python >= 3.12 (system python3 on macOS is 3.9)
py="$("$ROOT/scripts/find-python.sh" 2>/dev/null)"
if [ -n "$py" ]; then ok python "$("$py" --version 2>&1 | cut -d' ' -f2) ($py)"
else bad python "no Python >= 3.12 found: brew install python@3.13"; fi

# Docker daemon + compose v2
if command -v docker >/dev/null; then
  if docker info >/dev/null 2>&1; then
    mem_gb=$(( $(docker info --format '{{.MemTotal}}') / 1024 / 1024 / 1024 ))
    ok docker "$(docker version --format '{{.Server.Version}}'), VM memory ${mem_gb} GB"
  else bad docker "installed but the daemon is not running: start Docker Desktop"; fi
  if docker compose version >/dev/null 2>&1; then ok compose "$(docker compose version --short)"
  else bad compose "docker compose v2 missing"; fi
else bad docker "missing: install Docker Desktop, OrbStack or Colima"; fi

for t in git jq curl; do
  if command -v $t >/dev/null; then ok $t "$(command -v $t)"; else bad $t "missing: brew install $t"; fi
done

echo "Project"
if [ -x "$ROOT/agents/.venv/bin/python" ]; then ok agents-venv "agents/.venv"
else warn agents-venv "missing: make setup"; fi
if [ -f "$ENV_FILE" ]; then ok env-file "deploy/local/.env"
else warn env-file "missing: make setup (copies .env.example)"; fi

echo "Model provider"
provider="$(env_get FACTORY_MODEL_PROVIDER)"
provider="${provider:-unset}"
case "$provider" in
  ollama)
    host="$(env_get OLLAMA_HOST)"; host="${host:-http://localhost:11434}"
    # The .env host is for containers; probe from the host side.
    probe="${host/host.docker.internal/localhost}"
    model="$(env_get FACTORY_MODEL_ID)"; model="${model:-gemma4:latest}"
    if ! command -v ollama >/dev/null; then bad ollama "missing: brew install ollama (or the Ollama app)"
    elif ! curl -sf -m 3 "$probe/api/tags" >/dev/null; then bad ollama "not reachable at $probe: start the Ollama app or 'ollama serve'"
    elif curl -sf -m 3 "$probe/api/tags" | jq -e --arg m "$model" '[.models[].name] | index($m) != null' >/dev/null; then
      ok ollama "$model pulled ($probe)"
    else warn ollama "$model not pulled: make ollama-pull (pulled: $(curl -sf "$probe/api/tags" | jq -r '[.models[].name] | join(", ")'))"; fi
    ;;
  anthropic)
    key="$(env_get ANTHROPIC_API_KEY)"
    if [ -n "$key" ] || [ -n "${ANTHROPIC_API_KEY:-}" ]; then ok anthropic "API key set"
    else bad anthropic "ANTHROPIC_API_KEY not set in deploy/local/.env"; fi
    ;;
  bedrock) warn provider "bedrock is the aws profile; local runs use anthropic or ollama" ;;
  *) warn provider "FACTORY_MODEL_PROVIDER $provider: set anthropic or ollama in deploy/local/.env" ;;
esac

echo "Optional"
if command -v gh >/dev/null; then
  if gh auth status >/dev/null 2>&1; then ok gh "authenticated"; else warn gh "not logged in: gh auth login"; fi
else warn gh "missing (PR workflows): brew install gh"; fi

echo
if [ $fail -ne 0 ]; then echo "doctor: required checks failed"; exit 1; fi
echo "doctor: ready"
