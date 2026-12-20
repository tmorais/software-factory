# Spec 160: Reserve one active self order

| Field | Value |
|---|---|
| Issue | #160 |
| Pillar / ADR | P13 / ADR-0025 |
| Status | Draft |

## Problem
A caller can skip the compiler. Seven configured adapters alone cannot establish a safe local execution profile or exclude concurrent runs.

## Scope
Part of #109, S109-5 through S109-6. Only the scenarios below are implemented here.
Apply to tmorais/software-factory case-insensitively. Use synthetic requests and isolated services. No cutover, live self-run, charter, guardrail, workflow or verification command changes.

## Contract
POST /v1/workorders validates before checking runtime eligibility, then reserves before starting. Reject without a row or start on validation, readiness or contention errors. POST /v1/workorders:validate checks content only. Keep ordinary targets on their existing validation, queues and concurrency rules.

## Scenarios

### S160-1: One durable admission wins
- **Given** two API instances using independent pools on one isolated Postgres database
- **When** a barrier releases distinct self IDs concurrently with case variants
- **Then** observe one 202, one 409, one row and one start. Repeat during accepted, running and awaiting-human. A concurrent unrelated target succeeds. Duplicate IDs retain conflict semantics.
- **Test level:** Postgres integration, TestSelfAdmissionRace in internal/workorder/pgstore/self_admission_test.go using real HTTP handlers and spy runners

### S160-2: Release only after a known outcome
- **Given** a reserved order with delayed start acknowledgement, timeout or process loss
- **When** status advances before the acknowledgement, or a start may have reached Temporal
- **Then** never regress status or admit a second run on uncertainty. Reconcile by workflow ID before release. Prove definite start refusal and each Status.Terminal outcome permit a fresh ID exactly once and stale updates cannot reopen the old order.
- **Test level:** unit and Postgres integration, TestSelfStartOutcome in internal/api/api_test.go and TestSelfRelease in internal/workorder/pgstore/self_admission_test.go

### S180-1: InvalidArgument after a committed start (S160-2)
- **Given** Temporal committed the first start but its response was lost
- **When** the SDK retry returns InvalidArgument
- **Then** look up the workflow by Work Order ID, retain the slot and record the existing run without starting again. Keep the reservation if lookup is inconclusive.
- **Test level:** unit, TestSelfStartOutcome and TestTemporalStartErrors in internal/api

## Implementation map
Add internal/workorder/pgstore/migrations/0003_self_active.sql partial unique index on case-folded self repo for nonterminal rows. Fail migration on existing collisions without deleting data. Map conflicts in internal/workorder/pgstore/pgstore.go Store.Create, guard Store.SetStatus and handle start outcomes in internal/api/api.go Server.create with internal/api/temporal.go TemporalRunner.Start and new Describe-based reconciliation. Preserve the reservation on unknown outcomes including lookup failure.

## Open questions
None.
