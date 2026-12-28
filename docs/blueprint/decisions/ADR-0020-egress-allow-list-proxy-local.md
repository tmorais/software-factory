# ADR-0020 — Egress allow-list for the local profile: internal networks plus Squid forward proxies

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way (pillar lead) |
| Date | 2026-12-11 |
| Deciders | Platform / security (local profile) |
| Pillars affected | P08 (isolation), P12 (security), P04 (agent runtime) |
| Revisit trigger | The local profile adopts a runtime with native per-host egress rules (gVisor, Kata, Cilium), a verification step needs hosts outside the allow-list more than once a week, or a client in the agent image stops honouring `HTTPS_PROXY` |

## Context
- ADR-0014 requires container hardening in the local profile (step 12): non-root, read-only root, `cap_drop: ALL`, no Docker
  socket, and an **egress allow-list**. The first four are done; the ci-runner already sits on an `internal: true` network.
- Plain Docker has no per-host egress rule. A container on a normal bridge network can reach anything the host can,
  including `*.amazonaws.com`, the cloud metadata address and every port on the host.
- What each container legitimately needs: the agent, the model endpoint only (Ollama on the host, or `api.anthropic.com` when
  `FACTORY_MODEL_PROVIDER=anthropic`); factoryd, GitHub only (`github.com`, `api.github.com`); the ci-runner, nothing.
  Internal traffic (temporal, flagd, postgres, the Collector, agent, ci-runner) stays on Docker networks.
- An `internal: true` network has no gateway, but Docker cannot publish ports from containers that are only on internal
  networks. factoryd (:8080) and the agent (:8090) are published today.
- `aws` profile equivalent: security groups, VPC endpoints and an egress gateway. This ADR is the local stand-in.

## Decision
We will put every container that talks to the outside on `internal: true` networks only, and give it exactly one way out: a
Squid forward proxy (`software-factory/egress`, Alpine `squid`, run non-root and read-only) with a `host:port` allow-list and
`http_access deny all`; clients get `HTTP(S)_PROXY` and an explicit `NO_PROXY` for internal names.

- `egress-agent` (network `agent-egress`, shared only with the agent): the model endpoint derived from
  `FACTORY_MODEL_PROVIDER` / `OLLAMA_HOST`, plus `FACTORY_EGRESS_ALLOW_AGENT`.
- `egress-factoryd` (network `gh-egress`, shared only with factoryd): `github.com:443`, `api.github.com:443`, plus
  `FACTORY_EGRESS_ALLOW_FACTORYD`.
- Two proxies, not one, so the agent can never reach GitHub and factoryd can never reach a model endpoint.
- `host-edge`, a socat relay from the same image, publishes `127.0.0.1:8080` and `127.0.0.1:8090` and forwards to factoryd and
  the agent over the internal `agent-net` network. Postgres, temporal and flagd join `default` only to publish their ports.
- `make egress-check` proves the allow-list from inside the containers.

> **Amended by [ADR-0031](ADR-0031-local-model-gateway.md) (2026-12-28):** with `FACTORY_MODEL_PROVIDER=anthropic` the
> agent reaches the model through `model-gateway`, which uses the Anthropic-only proxy; `egress-agent` allows no
> Anthropic host. With Ollama on `http://`, `egress-agent` allows only `POST /api/chat`, `GET /api/tags` and
> `GET /api/version` (spec 298).

## Options considered
| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| Squid forward proxy on internal networks (chosen) | Fail closed by topology (no route) and by policy (deny all); host and port allow-list; CONNECT keeps TLS end to end; access log | One more image; clients must honour proxy env | n/a |
| tinyproxy | Smaller | Weaker ACLs (filter file matches hosts, no port ACL per host), thinner logging | Port restriction per host matters (Ollama :11434 but not other host ports) |
| Host firewall (pf / iptables DOCKER-USER) | Real packet filter | Needs root on the host, differs on macOS Docker Desktop (VM), not in the repo | Breaks "no host changes" for `make setup` |
| Env-only (`HTTPS_PROXY` on a normal bridge) | Trivial | Not fail closed: a process that ignores the variable goes direct | Violates fail closed |
| `extra_hosts`/DNS tricks (null DNS) | No new image | Direct IPs still work | Not a control |
| Envoy / mitmproxy | Richer policy | Heavier, TLS inspection wanted for nothing here | Over-engineered for a host allow-list |

## Consequences
- **Positive:** a non-allowed host is unreachable, not unconfigured: there is no route, and the only exit denies by default.
  Agents and verify commands cannot call AWS, GitHub (agent) or the metadata service. The ci-runner is unchanged and still has
  no proxy to ask.
- **Negative / costs:** three extra containers (two proxies, one relay), a Squid dependency, some compose complexity.
  Agent-side verify commands that download dependencies (pip, npm, go modules) now fail unless the host is added to
  `FACTORY_EGRESS_ALLOW_AGENT`. Proxies add a few milliseconds per connection.
- **Risks / mitigations:**
  - A client ignoring proxy env fails with no route instead of leaking (the Ollama client and urllib verified live; Go and git honour the variables by design, and only the proxy leg to GitHub is exercised without credentials).
  - An allowed host can be a tunnel for exfiltration (GitHub accepts pushes from factoryd by design). Allow-list is
    host-level, not content-level.
  - Squid does not fall back to IPv4 when `host.docker.internal` has an unreachable AAAA record; the proxies run with
    `net.ipv6.conf.all.disable_ipv6=1` (verified).
  - Telemetry bypasses the proxy: the Collector sits on `agent-net` and is in `NO_PROXY`. It also joins `default` to publish
    its ports and so has direct egress (it exports nowhere today).

## Fitness function
`make egress-check` (run in CI against the default fakes, `EGRESS_CHECK_SKIP_MODEL=1`) must pass: from inside the agent, direct
connects to the internet and to `host.docker.internal` fail; its proxy answers 403 for example.com, `*.amazonaws.com`, GitHub,
`169.254.169.254` and other host ports; factoryd reaches only GitHub; the ci-runner cannot reach anything or resolve a proxy.
Locally the same command must show the model endpoint answering 200 through the proxy. Guardrail: zero `HTTP 200` for a host
not in the allow-list.

## Kill criterion (if Experimental)
n/a (Proposed).

## History
- 2026-12-11: proposed with local-profile step 12.
- 2026-12-28: Amended by ADR-0031 (local model gateway): note added under Decision.
