# Spec 64: Require real adapters for self-hosting

| Field | Value |
|---|---|
| Issue | #64 (S49-12) |
| Pillar / ADR | P08 / ADR-0014, ADR-0025 |
| Status | Proposed |

## Problem
A simulated adapter can make a self-hosted change look verified or landed without doing the work.

## Scope
Check factoryd's configured modes at creation. Worker discovery, readiness probes, kill flags and cutover stay separate.

## Contract
After Work Order validation, POST /v1/workorders for `tmorais/software-factory` (case insensitive)
requires agent=http, ci=container, risk=rules, lander=github, policy=cedar, store=postgres
and audit=postgres. Return 409 with the required settings for every mismatch before writing or starting.
The validation endpoint remains independent of runtime configuration.

## Scenarios
### S64-1 — Incomplete configuration
Given a valid self target, when any mode differs (including hybrid or an unset mode),
then creation returns 409 naming the missing settings, with no record or workflow.

### S64-2 — Real configuration
Given all seven required modes, when a valid self target is submitted,
then normal creation returns 202 and starts one workflow.

### S64-3 — Sandbox
Given default adapters, when a valid tmorais/factory-sandbox order is submitted,
then normal creation returns 202 and starts one workflow.

## Non-functional
Use only local configuration and report no credentials.

## Open questions
None.
