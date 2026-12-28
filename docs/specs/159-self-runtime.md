# Spec 159: Require local self worker eligibility

| Field | Value |
|---|---|
| Issue | #159 |
| Pillar / ADR | P13 / ADR-0025 (model changed in #324) |
| Status | Draft |

## Problem
A caller can skip the compiler. Seven configured adapters alone cannot establish a safe local execution profile or exclude concurrent runs.

## Scope
Part of #109, S109-4 through S109-4. Only the scenarios below are implemented here.
Apply to tmorais/software-factory case-insensitively. Use synthetic requests and isolated services. No cutover, live self-run, charter, guardrail, workflow or verification command changes.

## Contract
POST /v1/workorders validates before checking runtime eligibility, then reserves before starting. Reject without a row or start on validation, readiness or contention errors. POST /v1/workorders:validate checks content only. Keep ordinary targets on their existing validation, queues and concurrency rules.

## Scenarios

### S159-1: Only the local profile can serve self work
- **Given** deploy/local/self-hosting.env.example rendered with the App overlay and otel profile and synthetic secrets
- **When** testing combined and split processes with agent=http, ci=container, risk=rules, lander=github, policy=cedar, store=postgres and audit=postgres
- **Then** require App installation credentials, configured OTLP and implementing agent evidence for provider anthropic, model claude-sonnet-5-6 and endpoint origin `http://model-gateway:8088` (#324). Mutate each independently, including token-only, hybrid, any other provider (including the previous local model `ollama`/`qwen3.8:27b`), any other endpoint (the public Anthropic API, another host, scheme or port, a path), missing evidence and model drift. Evidence publishes the origin only; unsupported paths are reported empty and never echoed. Re-check the agent's current evidence at every self-hosting admission, including split mode (a valid startup verdict never outlives the agent), refusing with 409, no row and no start when it fails or is unconfigured, and again at execution. Self work uses task queue version v3, so a worker that still requires the previous model is never counted. Exclude ineligible self workers and refuse creation with 409 when readiness cannot be established. Never fall back in either direction or expose secrets; evidence never says whether a key exists. Preserve ordinary queues.
- **Test level:** unit and rendered Compose, TestSelfProfile in cmd/factoryd/self_profile_test.go and deploy/local/self_profile_test.go, fake agent HTTP tests

### S159-2: The run stops at the order's cap
- **Given** a self-hosted implementer run with `max_usd`, and `remaining_usd` from factoryd (`max_usd` less what earlier attempts of the order spent, never below 0)
- **When** the spend of the run reaches the lower of the two
- **Then** no further model call is made, the status is `budget-exceeded`, the full spend is reported and nothing is pushed. At most the call already in flight passes the cap. A `remaining_usd` that is not a finite number of at least 0 is refused.
- **Test level:** unit with a scripted model, agents/tests/test_run_limits.py; internal/agenthttp

### S159-3: The run stops at its other limits
- **Given** a self-hosted implementer run
- **When** it has made 50 model calls, had 3 failed `verify` calls (a timeout or a command that cannot start counts), or is 25 minutes old
- **Then** no further model call is made. `verify` gets only the time left until the deadline and is not started after it. The deadline is checked between calls: a model call in flight is not cut, and the 15 minutes up to factoryd's 40-minute HTTP timeout are its margin.
- **Test level:** unit with a scripted model, agents/tests/test_run_limits.py

The limits are fixed constants. The turn limit is derived, not measured, because no per-task call counts were kept: the Sonnet trial (#251) used under 40K input tokens per task on average, and one call carries about 2K of prompt and tool definitions at least, so a task made at most about 20 calls. 50 leaves room for work across several files. The budget is the main stop.

### S159-4: A stopped run is pushed only if its tree passed
- **Given** a run stopped by the turn, verify or deadline limit
- **When** the last `verify` passed and nothing was written or edited after it
- **Then** the status is `completed`; otherwise it is `limit-reached: <reason>`, the spend is reported and charged, and factoryd pushes nothing.
- **Test level:** unit, agents/tests/test_run_limits.py; internal/agenthttp

### S159-5: Reserve the remaining self-hosting allowance when usage is incomplete
- **Given** a self-hosted Work Order whose agent or Auto-Fix attempt fails without complete cost information
- **When** the workflow accounts for the attempt
- **Then** it reserves the unused allowance or the reported partial cost, whichever is greater. It records `cost_known=false` and the reservation reason, halts for reconciliation and makes no further attempt. A kill switch halt keeps its reason.
- **And** known costs retain the usual retry and budget checks. Histories that already processed the failure replay their recorded behavior.
- **Test level:** Temporal testsuite, internal/playbook/failed_attempt_test.go

## Implementation map
Add deploy/local/self-hosting.env.example and wire deploy/local/docker-compose.yml factoryd and agent-upgrader. Use cmd/factoryd/main.go main and github_auth.go githubTokens, internal/api/api.go AdapterModes.missingForSelfHosting, internal/api/temporal.go AdapterModes.WorkerQueues and TemporalRunner.SelfHostingReady. Verify effective agent settings via agents/src/factory_agents/kit/http_runtime.py make_server and models.py ModelConfig.from_env with tests in agents/tests/test_self_profile.py. Require fresh evidence and reject drift at execution. Drain incompatible pollers before rollout.

## Open questions
None.
