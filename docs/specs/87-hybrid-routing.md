# Spec 87 — Default hybrid routing

| Field | Value |
|---|---|
| Issue | #87 |
| Pillar / ADR | P03 / ADR-0010, ADR-0014, ADR-0020 |
| Status | Implemented |

## Problem
The [pilot](../blueprint/platform/02-orca-hybrid-pilot.md) relies on an operator for handoffs. A real worker needs to make those decisions consistently on every attempt.

## Scope
- **In:** Initial changes and Auto-Fix in the HTTP runner, Compose wiring and explicit compatibility modes.
- **Out:** Changes to Work Order v0, autonomy, landing and repository review policy.

## Contract
Default FACTORY_AGENT=hybrid. Explicit http and fake retain their meanings.
POST /invocations adds a role (plan, implement, review) echoed in the response.
Frontier requests carry role, order ID, remaining budget and task text including review evidence. Only implementation receives the workspace.
Use the staged tree for isolated verification and review before publishing.
Use separate Strands services with isolated model proxies. Configure the frontier with FACTORY_FRONTIER_API_KEY
and optional FACTORY_FRONTIER_MODEL_ID. CI demos select fake explicitly and check frontier network isolation. Health probes include all three endpoints.
Reject empty, non-UTF8, binary or over-64,000-byte patches. Limit the Ollama worker to two model turns.
Require an exact APPROVE verdict and a matching Git tree at publication.

## Scenarios
### S87-1 — Routing
Given a configured default worker, when an initial or repair attempt runs, then a frontier plan precedes local edits, isolated verification and fresh frontier approval of the staged change before push. Integration.
### S87-2 — Fail closed
Given failed verification, invalid responses, rejection, kill or exhausted budget, when routing, then stop before publication and account for incurred costs. Integration.
### S87-3 — Role isolation
Given a role request, when constructing Strands agents, then frontier roles have no tools and the Ollama worker has no command tool or cloud fallback. Unit.
### S87-4 — Compatibility
Given explicit fake or http configuration, when building the runner, then preserve legacy behavior. Unit.

## Non-functional
Keep raw check logs local to implementation. No extra Temporal activities. Preserve unknown-spend estimates and charge known prior stages.

## Open questions
None.
