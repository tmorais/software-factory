# Spec 162: Verify durable self exclusion

| Field | Value |
|---|---|
| Issue | #162 |
| Pillar / ADR | P13 / ADR-0025 |
| Status | Draft |

## Problem
A caller can skip the compiler. Seven configured adapters alone cannot establish a safe local execution profile or exclude concurrent runs.

## Scope
Part of #109, S109-7 through S109-7. Only the scenarios below are implemented here.
Apply to tmorais/software-factory case-insensitively. Use synthetic requests and isolated services. No cutover, live self-run, charter, guardrail, workflow or verification command changes.

## Contract
POST /v1/workorders validates before checking runtime eligibility, then reserves before starting. Reject without a row or start on validation, readiness or contention errors. POST /v1/workorders:validate checks content only. Keep ordinary targets on their existing validation, queues and concurrency rules.

## Scenarios

### S162-1: Restart preserves exclusion
- **Given** the durable Compose stack from #63 and a synthetic workflow paused at the human gate
- **When** racing another create across API, worker and Temporal restart with volumes retained
- **Then** the original workflow and run IDs resume, no second self start occurs, unrelated work progresses after recovery and exactly one new self admission succeeds after confirmed completion. Capture IDs and counts with fake effects only.
- **Test level:** isolated Compose integration, TestSelfAdmissionRestart in test/e2e/self_restart_test.go, blocked by PR #150 and #157, #159, #160

## Implementation map
After PR #150 lands, add test/e2e/self_restart_test.go TestSelfAdmissionRestart against deploy/local/docker-compose.yml durable services. Use an isolated project and disposable volumes, explicit readiness barriers and fake activities. Skip explicitly when prerequisites are absent. Never target a live repository.

## Open questions
None.
