# Spec 64: Require real adapters for self-hosting

| Field | Value |
|---|---|
| Issue | #64 (S49-12) |
| Pillar / ADR | P08 / ADR-0014, ADR-0025 |
| Status | Proposed |

## Problem
A simulated adapter can make a self-hosted change look verified or landed without doing the work.

## Scope
Check both the API configuration and worker eligibility at creation. Kill flags and cutover stay separate.

## Contract
After Work Order validation, POST /v1/workorders for `tmorais/software-factory` (case insensitive)
requires agent=http, ci=container, risk=rules, lander=github, policy=cedar, store=postgres
and audit=postgres. Return 409 with the required settings for every mismatch before writing or starting.
Only workers with all seven required modes poll `factory-playbooks-self-hosting-v1`.
Self-target workflows start exclusively there. Their activities inherit that queue.
All workers still serve `factory-playbooks` for other targets. This applies equally
to combined processes and separate API and worker processes in the same Temporal namespace.
The API must see recent workflow and activity pollers on the dedicated queue before writing.
A failed lookup or missing evidence returns 409 with the required worker settings.
The validation endpoint remains independent of runtime configuration.

## Scenarios
### S64-1 — Incomplete configuration
Given a valid self target, when any mode differs (including hybrid or an unset mode),
then creation returns 409 naming the missing settings, with no record or workflow.

### S64-2 — Real configuration
Given all seven required modes and an eligible worker, when a valid self target is submitted,
then normal creation returns 202 and starts one workflow.

### S64-3 — Sandbox
Given default adapters, when a valid tmorais/factory-sandbox order is submitted,
then normal creation returns 202 and starts one workflow.

### S64-4 — No evidence of an eligible worker
Given a real API with no worker, only fake workers, stale or incomplete poller information,
or a Temporal lookup error, when a self target is submitted, return 409 without persistence or start.

### S64-5 — Split and mixed workers
Given an eligible worker running alongside the API or separately, with or without fake peers,
when a valid self target is submitted, start it only on the dedicated queue.
A worker with even one fake mode must never poll that queue.

## Non-functional
Bound the two Temporal lookups together to five seconds. Accept poller access less than 75 seconds
old to cover a 60-second long poll and renewal jitter. Poller history cannot guarantee continued
availability after a worker stops. A queued order waits for an eligible worker and never falls back
to the general queue. As with the general queue, assume trusted factoryd deployments in the namespace.
Report no credentials.

## Open questions
None.
