# Spec 85 — Orca hybrid Console pilot

| Field | Value |
|---|---|
| Issue | #85 |
| Pillar / ADR | P03 / ADR-0010 |
| Status | Implemented |

## Problem
Developers need a reproducible task for evaluating a local worker under frontier review while preserving [factory-mode execution](../blueprint/decisions/ADR-0010-strands-agents-for-factory-mode.md).

## Scope
- **In:** Operator guide, optional worker profile, offline verification and Console regression tests.
- **Out:** Runtime routing, automatic delivery and changes to timestamp behavior.

## Contract
The worker may edit only console/test/format.test.mjs. The operator runs
`bash tools/hybrid-pilot/verify-console.sh` to check syntax, run the suite and compare file hashes.
The following unit scenarios define an acceptable patch.

## Scenarios
### S85-1 — Offset conversion
Given 2025-01-02T03:04:05+03:00, when fmtTime runs, then it returns 2025-01-02 00:04:05 UTC.

### S85-2 — Missing time
Given an empty string, when fmtTime runs, then it returns unknown.

### S85-3 — Invalid time
Given not-a-timestamp, when fmtTime runs, then it returns the input unchanged.

## Non-functional
Limit the worker to two steps with no cloud fallback. Keep raw logs local.
Stop on unavailable dependencies or incomplete checks.

## Open questions
None.
