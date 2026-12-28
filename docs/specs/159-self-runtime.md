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

## Implementation map
Add deploy/local/self-hosting.env.example and wire deploy/local/docker-compose.yml factoryd and agent-upgrader. Use cmd/factoryd/main.go main and github_auth.go githubTokens, internal/api/api.go AdapterModes.missingForSelfHosting, internal/api/temporal.go AdapterModes.WorkerQueues and TemporalRunner.SelfHostingReady. Verify effective agent settings via agents/src/factory_agents/kit/http_runtime.py make_server and models.py ModelConfig.from_env with tests in agents/tests/test_self_profile.py. Require fresh evidence and reject drift at execution. Drain incompatible pollers before rollout.

## Open questions
None.
