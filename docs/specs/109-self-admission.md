# Spec 109: Enforce the local A2 self-target profile at admission

| Field | Value |
|---|---|
| Issue | #109 |
| Pillar / ADR | P13 / ADR-0025 |
| Status | Draft |

## Problem
A caller can skip the compiler. Seven configured adapters alone cannot establish a safe local execution profile or exclude concurrent runs.

## Scope
Apply to tmorais/software-factory case-insensitively. Use synthetic requests and isolated services. No cutover, live self-run, charter, guardrail, workflow or verification command changes.

## Contract
POST /v1/workorders validates before checking runtime eligibility, then reserves before starting. Reject without a row or start on validation, readiness or contention errors. POST /v1/workorders:validate checks content only. Keep ordinary targets on their existing validation, queues and concurrency rules.

## Scenarios

### S109-1: Direct requests obey the A2 boundary
- **Given** otherwise valid compiler-shaped requests for each work class and autonomy level
- **When** both endpoints receive them with mixed-case self targets
- **Then** only feature, refactor and bugfix at exactly A2 qualify. Return 400 naming ceiling A2 for feature/refactor above ceiling (S49-4), 422 for other semantic violations including A3 bugfix. Preserve ordinary 422 responses.
- **Test level:** unit, TestSelfAdmissionClass in internal/api/api_test.go

### S109-2: Direct requests preserve compiler safeguards
- **Given** the complete union of ForbiddenAlways and ForbiddenFirst from wocompile.DefaultConfig and exact command `make verify`
- **When** callers omit each entry individually, substitute a narrower pattern, append shell text or whitespace to the command, or submit zero, negative or over-cap USD
- **Then** reject each with 422 identifying the field. Accept reordered sets with extra prohibitions and positive amounts up to $15 feature/refactor or $8 bugfix. Test one cent below, at and above each cap.
- **Test level:** unit, TestSelfAdmissionPolicy in internal/api/api_test.go

### S109-3: Preserve the adapter gate
- **Given** a valid direct request and spies for storage and Temporal
- **When** one of seven adapters is fake or worker evidence is stale, incomplete or unavailable
- **Then** return 409 naming required settings (S49-12), with zero writes and starts. With eligible workers return 202 and start once. A sandbox control still accepts fakes.
- **Test level:** unit, extend TestCreateAdapterAdmission in internal/api/api_test.go and readiness cases in internal/api/worker_admission_test.go

### S109-4: Only the local profile can serve self work
- **Given** deploy/local/self-hosting.env.example rendered with the App overlay and otel profile and synthetic secrets
- **When** testing combined and split processes with agent=http, ci=container, risk=rules, lander=github, policy=cedar, store=postgres and audit=postgres
- **Then** require App installation credentials, configured OTLP and implementing agent evidence for provider anthropic, model claude-sonnet-5-6 and endpoint origin `http://model-gateway:8088` (#324). Mutate each independently, including token-only, hybrid, another provider or endpoint, missing evidence and model drift. Exclude ineligible self workers and refuse creation with 409 when readiness cannot be established. Never fall back or expose secrets. Preserve ordinary queues.
- **Test level:** unit and rendered Compose, TestSelfProfile in cmd/factoryd/self_profile_test.go and deploy/local/self_profile_test.go, fake agent HTTP tests

### S109-5: One durable admission wins
- **Given** two API instances using independent pools on one isolated Postgres database
- **When** a barrier releases distinct self IDs concurrently with case variants
- **Then** observe one 202, one 409, one row and one start. Repeat during accepted, running and awaiting-human. A concurrent unrelated target succeeds. Duplicate IDs retain conflict semantics.
- **Test level:** Postgres integration, TestSelfAdmissionRace in internal/workorder/pgstore/self_admission_test.go using real HTTP handlers and spy runners

### S109-6: Release only after a known outcome
- **Given** a reserved order with delayed start acknowledgement, timeout or process loss
- **When** status advances before the acknowledgement, or a start may have reached Temporal
- **Then** never regress status or admit a second run on uncertainty. Reconcile by workflow ID before release. Prove definite start refusal and each Status.Terminal outcome permit a fresh ID exactly once and stale updates cannot reopen the old order.
- **Test level:** unit and Postgres integration, TestSelfStartOutcome in internal/api/api_test.go and TestSelfRelease in internal/workorder/pgstore/self_admission_test.go

### S109-7: Restart preserves exclusion
- **Given** the durable Compose stack from #63 and a synthetic workflow paused at the human gate
- **When** racing another create across API, worker and Temporal restart with volumes retained
- **Then** the original workflow and run IDs resume, no second self start occurs, unrelated work progresses after recovery and exactly one new self admission succeeds after confirmed completion. Capture IDs and counts with fake effects only.
- **Test level:** isolated Compose integration, TestSelfAdmissionRestart in test/e2e/self_restart_test.go, blocked by PR #150 and #157, #159, #160

## Implementation map

- [#157](157-self-request.md) — internal/api/api.go Server.parse and Server.create, new internal/api/self_profile.go validateSelfOrder. Reuse isSelfTarget, workorder.Validate, MaxAutonomy and internal/wocompile/wocompile.go DefaultConfig. Keep the S49-4 exception narrowly scoped. Update valid self fixtures before testing adapter failures.

- [#159](159-self-runtime.md) — Add deploy/local/self-hosting.env.example and wire deploy/local/docker-compose.yml factoryd and agent-upgrader. Use cmd/factoryd/main.go main and github_auth.go githubTokens, internal/api/api.go AdapterModes.missingForSelfHosting, internal/api/temporal.go AdapterModes.WorkerQueues and TemporalRunner.SelfHostingReady. Verify effective agent settings via agents/src/factory_agents/kit/http_runtime.py make_server and models.py ModelConfig.from_env with tests in agents/tests/test_self_profile.py. Require fresh evidence and reject drift at execution. Drain incompatible pollers before rollout.

- [#160](160-self-slot.md) — Add internal/workorder/pgstore/migrations/0003_self_active.sql partial unique index on case-folded self repo for nonterminal rows. Fail migration on existing collisions without deleting data. Map conflicts in internal/workorder/pgstore/pgstore.go Store.Create, guard Store.SetStatus and handle start outcomes in internal/api/api.go Server.create with internal/api/temporal.go TemporalRunner.Start and new Describe-based reconciliation. Preserve the reservation on unknown outcomes including lookup failure.

- [#162](162-self-restart.md) — After PR #150 lands, add test/e2e/self_restart_test.go TestSelfAdmissionRestart against deploy/local/docker-compose.yml durable services. Use an isolated project and disposable volumes, explicit readiness barriers and fake activities. Skip explicitly when prerequisites are absent. Never target a live repository.

## Open questions
None.
