# Spec 157: Validate direct self requests

| Field | Value |
|---|---|
| Issue | #157 |
| Pillar / ADR | P13 / ADR-0025 |
| Status | Draft |

## Problem
A caller can skip the compiler. Seven configured adapters alone cannot establish a safe local execution profile or exclude concurrent runs.

## Scope
Part of #109, S109-1 through S109-3. Only the scenarios below are implemented here.
Apply to tmorais/software-factory case-insensitively. Use synthetic requests and isolated services. No cutover, live self-run, charter, guardrail, workflow or verification command changes.

## Contract
POST /v1/workorders validates before checking runtime eligibility, then reserves before starting. Reject without a row or start on validation, readiness or contention errors. POST /v1/workorders:validate checks content only. Keep ordinary targets on their existing validation, queues and concurrency rules.

## Scenarios

### S157-1: Direct requests obey the A2 boundary
- **Given** otherwise valid compiler-shaped requests for each work class and autonomy level
- **When** both endpoints receive them with mixed-case self targets
- **Then** only feature, refactor and bugfix at exactly A2 qualify. Return 400 naming ceiling A2 for feature/refactor above ceiling (S49-4), 422 for other semantic violations including A3 bugfix. Preserve ordinary 422 responses.
- **Test level:** unit, TestSelfAdmissionClass in internal/api/self_profile_test.go

### S157-2: Direct requests preserve compiler safeguards
- **Given** the complete union of ForbiddenAlways and ForbiddenFirst from wocompile.DefaultConfig and exact command `make verify`
- **When** callers omit each entry individually, substitute a narrower pattern, append shell text or whitespace to the command, or submit zero, negative or over-cap USD
- **Then** reject each with 422 identifying the field. Accept reordered sets with extra prohibitions and positive amounts up to $15 feature/refactor or $8 bugfix. Test one cent below, at and above each cap.
- **Test level:** unit, TestSelfAdmissionPolicy in internal/api/self_profile_test.go

### S157-3: Preserve the adapter gate
- **Given** a valid direct request and spies for storage and Temporal
- **When** one of seven adapters is fake or worker evidence is stale, incomplete or unavailable
- **Then** return 409 naming required settings (S49-12), with zero writes and starts. With eligible workers return 202 and start once. A sandbox control still accepts fakes.
- **Test level:** unit, extend TestCreateAdapterAdmission in internal/api/self_profile_test.go and readiness cases in internal/api/worker_admission_test.go

## Implementation map
internal/api/api.go Server.parse and Server.create, new internal/api/self_profile.go validateSelfOrder. Reuse isSelfTarget, workorder.Validate, MaxAutonomy and internal/wocompile/wocompile.go DefaultConfig. Keep the S49-4 exception narrowly scoped. Update valid self fixtures before testing adapter failures.

## Open questions
None.
