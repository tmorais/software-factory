# software-factory

AWS-native software factory: Uber-style verification loops (agent → PR loop → risk → policy gate → land)
behind an AI-DLC plan contract. Blueprint and decisions: [`docs/blueprint/`](docs/blueprint/README.md).

## Status: W0 walking skeleton

| Piece | State |
|---|---|
| Work Order v0 contract (schema + Go + charter rules) | Built, tested, drift-guarded |
| Playbook workflow on Temporal (kill switch, Auto-Fix, budget, green lane / human gate, land) | Built, tested (unit + real Temporal e2e) |
| Factory API v1 (`POST /v1/workorders`, `GET /v1/workorders/{id}`, `POST …/decision`, `:validate`) | Built, tested |
| Kill switch on OpenFeature + flagd (fail-closed) | Built, tested against real flagd |
| Strands agent kit + dependency-upgrade agent (local HTTP + AgentCore entrypoints, container image) | Skeleton, tested without model calls; smoke-tested on Ollama |
| Real agent runner (local): clone → Strands agent → push → PR (`factoryd -agent=http`) | Built; live run opened tmorais/factory-sandbox#1 |
| Container CI (local): exact-SHA checkout, `verification_command` in `ci-runner`, GitHub check runs (`factoryd -ci=container`) | Built; live run: Auto-Fix round healed a failing check (tmorais/factory-sandbox#2) |
| Real adapters: AgentCore Runtime, Buildkite, GitHub merge queue, risk service, Firehose audit, DynamoDB | **Fakes only** |
| Model provider config (Anthropic API / Ollama / Bedrock, fail-closed) | Built, tested |
| Local profile, AWS optional (ADR-0014) | Proposed; plan in `docs/blueprint/platform/01-local-profile.md` |
| IaC / AWS accounts | Not started (ADR-0013 Proposed, `aws` profile only) |

## Quick start

Prereqs: Go 1.26+, Python 3.12+, Docker, `jq`; Ollama or an Anthropic API key for real agent runs.
`make doctor` checks them (read-only); `make setup` creates `agents/.venv`, `deploy/local/.env` and pulls images.

```bash
make doctor setup               # check the machine, one-time local setup
make test test-e2e              # everything green before you touch anything
make up                         # Temporal dev server (UI on :8233) + flagd
make run                        # Factory API on :8080 + playbook worker, fakes for external systems
# or, all in containers: make up-app   (factoryd :8080, agent :8090/ping; stop `make run` first)
make demo-create                # submit examples/workorders/dependency-upgrade.json
make demo-get                   # Work Order + live workflow state
```

Flip the kill switch: set `defaultVariant` to `"on"` for `factory-kill-global` in
`deploy/flags/factory-flags.flagd.json` (flagd hot-reloads), then submit a new Work Order.

Human gate demo: `go run ./cmd/factoryd -fake-risk=medium`, submit a Work Order with
`risk_ceiling: medium`, then:

```bash
curl -XPOST localhost:8080/v1/workorders/wo-2026-000123/decision -d '{"approve":true,"by":"thiago"}'
```

## Next slices (W0 order)
Local profile first (ADR-0014, [`01-local-profile.md`](docs/blueprint/platform/01-local-profile.md)); AWS follows.
1. Containerize `factoryd` and the agent (HTTP entrypoint); wire `deploy/local/.env` into Compose.
2. Real `RunAgent` (clone → Strands agent → push → PR) with Anthropic API or Ollama; GitHub App for the factory.
3. Container CI adapter + factory serial merge queue `Lander` (ADR-0008 amendment).
4. Postgres Work Order store, hash-chained audit, in-process Cedar gate, rules-only risk scorer, OTel Collector.
5. `aws` profile: [ADR-0013](docs/blueprint/decisions/ADR-0013-iac-tool.md) IaC (Proposed) → `factory-control`, EKS, Aurora, Temporal; AgentCore Runtime adapter; Firehose audit; gateway spike (ADR-0009).
