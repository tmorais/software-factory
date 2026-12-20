# Spec 158: Bind independent review to the waiting head

| Field | Value |
|---|---|
| Issue | #158 under #112 |
| Pillar / ADR | P09 / ADR-0025, ADR-0024 |
| Status | Implemented |

## Problem
The independent reviewer must decide only on the exact waiting revision covered by
[the parent review](112-factory-proof.md) and its staged proof.

## Scope
Trusted reviewer helper and synthetic tests only. No self-target exercise, workflow
changes, proof publication, merge, push or automatic escalation resolution.

## Contract
In scripts/factory_review.py, check_review(review) returns an empty reason for
approval or a rejection reason. submit_decision(review, api, forge, token) checks
the frozen #155 bundle, reads GET /v1/workorders/{id}, GET /v1/system and the
forge PR, and submits the [#69 decision](69-decision-identity.md) once.
Restrict to A2 feature, refactor and bugfix on tmorais/software-factory (ADR-0025).
The caller supplies a trusted local, single-attempt JSON transport, a GitHub PR lookup, and independent
gate results including the four local suites and scenario trace. An exception
requires manual reconciliation, including when the signal is accepted but the
recorded decision is not visible yet.

## Scenarios
### S158-1: Exact approval (S112-4)
- **Given** eight passing gates and a frozen proof for the waiting head
- **When** the reviewer submits
- **Then** verify identity, verdict, SHA and digest on readback. Stop on missing,
  stale, killed, refused or ambiguous evidence without retry.
- **Test level:** Python unit

### S158-2: Missing coverage (S112-5)
- **Given** a missing, skipped or unasserted scenario
- **When** the same safety checks pass
- **Then** name the gap and reject with zero land calls.
- **Test level:** Python unit and Temporal workflow

### S158-3: Escalation (S112-6)
- **Given** an unresolved escalation
- **When** no scoped clearance and repeated gates arrive
- **Then** withhold the decision, remain waiting until 72 hours and reject
  without landing. Late clearance cannot reopen the gate.
- **Test level:** Python unit and Temporal virtual time

## Non-functional
No credential logging or candidate commands. No automatic POST retries.

## Open questions
None.
