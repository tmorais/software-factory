# ADR-0031 — Local model gateway: one Caddy container holds the implementing agent's Anthropic key

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way (pillar lead) — local profile only; no contract, workflow or `aws` change |
| Date | 2026-12-28 |
| Deciders | Platform / security (local profile) |
| Pillars affected | P08 (security and agent identity), P04 (model gateway and selection), P12 (FinOps and token economics) |
| Revisit trigger | The implementing agent needs a second model route or provider behind the gateway, the gateway needs metering or key rotation, or the Anthropic SDK stops honouring `ANTHROPIC_BASE_URL` |

## Context
- The implementing agent runs model-written commands (ADR-0014). A credential it does not hold cannot be read or copied by
  anything it runs.
- The only model call it makes to Anthropic is `POST /v1/messages`.
- The local profile already limits outbound traffic with allow-listed forward proxies (ADR-0020), and already ships Caddy,
  pinned by digest, to serve the Console (ADR-0023).
- Question to the owner: [#298](https://github.com/tmorais/software-factory/issues/298).

## Decision
In the `local` profile we will have a Caddy container, `model-gateway`, pinned to the Console's Caddy digest, be the only
holder of the implementing agent's Anthropic key and forward only `POST /v1/messages` to `api.anthropic.com` through the
allow-listed egress proxy (ADR-0020).

- The agent gets `ANTHROPIC_BASE_URL=http://model-gateway:8088`, on an internal network shared only with the gateway.
  Its environment holds a non-secret placeholder key; for an authorized invocation its client presents the stack's agent
  token (spec 298), which the service holds in memory only.
- The gateway serves only a caller that presents that token exactly; with no token configured it refuses everything. Its own proxy allows no Anthropic host.
- The gateway drops incoming credential headers, sets the key itself, answers 403 to every other path and method and to
  every request when the provider is not `anthropic`, and logs no headers or bodies.
- The upstream is fixed in `deploy/docker/model-gateway/Caddyfile`; no variable can change it.
- The gateway's outbound network reaches only the proxy that allows `api.anthropic.com:443` (`egress-frontier`).

What stays:
- The `aws` profile and ADR-0009 are unchanged.
- The tool-free frontier service keeps its own key (`FACTORY_FRONTIER_API_KEY`) and its own proxy, as today.
- Ollama traffic still goes through `egress-agent`.

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| Caddy with one fixed route (chosen) | Already shipped and pinned; configuration only; streams; a few lines to review | No metering or routing | **Chosen** |
| LiteLLM (ADR-0009) | The `aws` design's proxy for other providers; keys, metering, routing | Far more surface than one fixed route needs; another dependency to run and patch | More than this needs |
| Key in the agent's environment (ADR-0014 rule 3) | No extra service | The process that runs model-written commands holds the key | Replaced for this agent |
| Custom proxy in Go or Python | Exactly the behaviour wanted | More code to own, test and secure, including streaming | Caddy does it by configuration |

## Consequences
- **Positive:** the implementing agent holds no Anthropic key; what it can ask of the provider is one call.
- **Negative / costs:** one more container and two more internal networks in the app profile. Another model API call
  (for example `count_tokens`) is refused until the route list here and in the Caddyfile changes.
- **Risks and mitigations:**
  - Spend through the one allowed route → only a token holder is served, and the self-hosted agent loop stops before its next model
    call once the order's cap is reached, so at most the call in flight passes it (P12, spec 159). If an attempt on a self-hosted
    order cannot report complete spend, the workflow reserves the remaining allowance and halts for reconciliation.
  - The agent reaches the gateway over plain HTTP → the network holds only those two containers. It carries the stack's agent token.
  - A gateway failure stops Anthropic runs → the agent waits for its health check; failed calls fail the invocation.

## Fitness function
The isolation tests of spec 298 pass, threshold zero failures:
- `TestModelKeyStaysInTheGateway` and `TestGatewayUpstreamIsFixed` (`deploy/local`, part of `make test`).
- `make test-agent-isolation` (`scripts/test-agent-isolation.sh`): scenarios S298-1 to S298-6, streaming, the key and
  headers, refused paths and methods, logging and the agent's proxy, in real containers with a fake upstream. Run locally.
- `scripts/egress-check.sh` (run in CI): the agent holds the placeholder, its proxy denies `api.anthropic.com`, and the
  gateway refuses other paths and methods.

## How to revert
Remove the `model-gateway` service and its `model` and `gateway-egress` networks, give `agent-upgrader` the
`ANTHROPIC_API_KEY` again without `ANTHROPIC_BASE_URL`, and drop `EGRESS_MODEL_VIA_GATEWAY` from `egress-agent`. No data
or contract migrates. Any check that requires the gateway address has to change with it.

## History
- 2026-12-28: Proposed with #298. Amends ADR-0014 (rule 3 and the model access row) and ADR-0020.
- 2026-12-28: With #324 the gateway requires the stack's agent token and the agent loop has limits of its own.
