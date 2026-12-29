# Spec 298: agent service isolation in the local stack

Status: Approved (owner approval on #298, 2026-12-28)
Issue: #298 · Pillar: P08 · ADR: ADR-0014, ADR-0020, ADR-0031

## Problem
The agent service runs model-written commands. This spec sets its boundary in the local stack: which credentials it
holds, who may send it work, what its commands inherit and where it can connect (P08; egress control, ADR-0020).

## Design
- **Model gateway.** A `model-gateway` service (app profile; Caddy) is the only holder of `ANTHROPIC_API_KEY` besides
  the tool-free frontier, which keeps its own `FACTORY_FRONTIER_API_KEY`. The agent calls it at
  `ANTHROPIC_BASE_URL=http://model-gateway:8088`. Its environment holds a fixed non-secret placeholder; for an
  invocation it has authorized, its client presents that invocation's bearer token instead, held in memory only. The
  gateway holds `FACTORY_AGENT_TOKEN` and serves only a caller that presents it exactly, in `x-api-key` or
  `Authorization: Bearer` (the SDK picks the header); a header that is present must be right, and an unset token
  refuses everything. It accepts bodies up to 10 MB and serves `POST /v1/messages`
  only, only with provider `anthropic`, forwards only to `https://api.anthropic.com` through the Anthropic-only egress
  proxy, and logs no headers or bodies. The agent and the gateway share a network of their own.
- **Agent egress.** With provider `ollama` the proxy allows `POST /api/chat`, `GET /api/tags` and
  `GET /api/version` on an `http://` `OLLAMA_HOST`, and no tunnel to it. An `https://` host can only be tunnelled, so
  it is allowed by host and port.
- **Command environment.** Verification commands (agent and ci-runner) start with an allowlist: `PATH`, `HOME`,
  `LANG`, `LC_ALL`, `TMPDIR` and the Go, Python and pip toolchain variables the images set. The service processes mark
  themselves non-dumpable on Linux. That covers the service process, not the container's init process, so the control
  for secrets is that the agent container's environment holds none (S298-2).
- **Endpoint authentication.** factoryd sends `Authorization: Bearer <token>` (`FACTORY_AGENT_TOKEN`). The agent and
  frontier hold only `FACTORY_AGENT_TOKEN_SHA256`. `make` generates one token per stack in a git- and docker-ignored
  file (mode 0600). The ci-runner, on a network only factoryd joins, is unchanged.
- **Self-hosting Temporal.** The self-hosting overlay publishes no Temporal port, keeps Temporal on the `control`
  network only, and turns the Temporal UI link off.

## Scenarios
- S298-1: With provider `anthropic`, a streamed request from the agent through the gateway reaches the upstream over
  the egress proxy, and the reply arrives incrementally.
- S298-2: The real model key is absent from the agent container, whose environment holds the placeholder.
- S298-3: The gateway answers 403 to every other path and method, and to everything when the provider is not
  `anthropic`.
- S298-4: An incoming `x-api-key`, `Authorization` or `Cookie` header never reaches the upstream; the gateway sets the
  key.
- S298-5: A failed upstream call logs no header or body.
- S298-6: With provider `anthropic` the agent's proxy allows no model host.
- S298-7: With provider `ollama` the proxy allows the listed calls and refuses other paths, methods and `CONNECT`.
- S298-8: A verification command sees the allowlisted variables and no service variable.
- S298-9: The service process is non-dumpable: a verification command cannot read its environment.
- S298-10: `POST /invocations` with the right token runs; with a missing or wrong token it answers 401 without running.
- S298-11: With a missing or malformed digest every invocation answers 401. `/ping` stays open.
- S298-12: factoryd sends the token to the agent and frontier; a 401 is a final rejection with nothing spent.
- S298-13: `make up-app`, `up-otel`, `up-intake` and `run` supply token and digest; the token file is private,
  ignored, reused across restarts, never printed, and removed by `make down`.
- S298-14: The self-hosting render publishes no Temporal port, Temporal joins `control` only, and factoryd returns no
  Temporal UI link. Other profiles are unchanged.
- S298-15: A plain `docker compose up` with no token and no model key still becomes healthy, and invocations are
  refused.

- S298-16: The gateway serves the service's own client and either header form with the exact token. It answers 403 to
  no credential, a wrong or placeholder value, the digest, a wrong value beside a right one, a repeated header and, with
  no token configured, everything; a body over 10 MB is refused. The upstream sees the real key only, never the token.
- S298-17: A verification command run by the service gets 403 from the gateway with the placeholder, the digest or no
  key, and finds the token in no process it can read, the init process and the health check included.

## Out of scope
Charter, workflow, policy, budgets, kill switch. The `aws` profile (AgentCore has its own authentication).

## Open questions
None.
