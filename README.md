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
| Strands agent kit + dependency-upgrade agent (AgentCore entrypoint) | Skeleton, tested without model calls |
| Real adapters: AgentCore Runtime, Buildkite, GitHub merge queue, risk service, Firehose audit, DynamoDB | **Fakes only** |
| IaC / AWS accounts | Not started (IaC tool decision open, see `infra/`) |

## Quick start

Prereqs: Go 1.26+, Python 3.12+, Docker, `jq`.

```bash
make test test-e2e              # everything green before you touch anything
make up                         # Temporal dev server (UI on :8233) + flagd
make run                        # Factory API on :8080 + playbook worker, fakes for external systems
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
1. [ADR-0013](docs/blueprint/decisions/ADR-0013-iac-tool.md) IaC tool (drafted, Proposed: awaiting Council) → `factory-control` account, EKS, Aurora, Temporal.
2. GitHub App per agent × org + real `Lander` on the native merge queue (ADR-0008).
3. `RunAgent` activity → AgentCore Runtime invoking the Strands upgrader (ADR-0010); H11 parity harness.
4. Audit sink → Firehose → S3 Object Lock (P09); DynamoDB Work Order store (P01).
5. Gateway spike: AgentCore Gateway → LiteLLM (ADR-0009, open question 1).
