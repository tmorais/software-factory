# ADR-0014 — Local-first factory: full loop on Docker and open source, AWS optional

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way (pillar lead) — adds a profile behind existing ports; the `aws` design is unchanged except the first-run merge queue (ADR-0008 note), which also sits behind the `Lander` port |
| Date | 2026-12-11 |
| Deciders | Dir. Factory Platform, Dir. SRE, Security Engineering |
| Pillars affected | P01, P03, P04, P06, P07, P08, P09, P10, P12, P15 |
| Revisit trigger | First untrusted repository run locally (isolation); or local and aws profiles diverge on a contract (Work Order, audit schema, Cedar policy) |

## Context
- Today the factory can only be exercised end to end with fakes. Every real adapter in the blueprint targets AWS
  (AgentCore, Bedrock, DynamoDB, Aurora, Firehose, CloudWatch) or a paid SaaS (GitHub Enterprise merge queue, Buildkite).
- We want to develop, demo and evaluate the factory on a laptop with Docker, using open source, before any AWS account exists.
- Production remains on AWS and should lean on open source where it can (`platform/00-build-stack.md` sourcing rule).
- The control plane already isolates external systems behind ports (`internal/playbook/activities.go`: Agent, CI,
  Risk, Lander, Audit, Store, kill switch), and fakes exist for each. Swapping adapters needs no workflow changes.
- Hidden AWS coupling found in the code (2026-12-11):
  - Strands builds `BedrockModel()` when handed `model=None` or a string model id. The upgrader passed `None` when
    `FACTORY_MODEL_ID` was unset. Fixed: `agents/src/factory_agents/kit/models.py` requires an explicit provider.
  - `bedrock-agentcore` was a hard dependency of the agent package. Fixed: moved to the `aws` extra.
  - The only agent entrypoint is the AgentCore Runtime app (`dependency_upgrader/app.py`). Still open.
- The repository is owned by a personal GitHub account. GitHub's native merge queue is limited to org-owned public
  repos, or private repos in orgs on Enterprise Cloud ([github/docs#46506](https://github.com/github/docs/issues/46506)).
  So the native queue is not available to the first run.

## Decision
We will run the whole factory loop in a **`local` profile** (Docker Compose, open source, Anthropic API or Ollama
models, no AWS account or credentials), next to the **`aws` production profile**. Both implement the same ports and
contracts, and AWS SDKs live only inside `aws` adapters.

### Profiles by port

| Port / concern | `aws` (production) | `local` | State today |
|---|---|---|---|
| Orchestration | Temporal on EKS, Aurora PostgreSQL (ADR-0007) | Temporal dev server in Compose; Temporal CLI dev server with embedded SQLite on a project-scoped named volume when persistence matters (local equivalent of Aurora PostgreSQL; door: two-way, fitness: restarting Temporal during an `awaiting-human` run resumes it) | Dev server exists |
| Work Order store | DynamoDB | Postgres in Compose (in-memory for tests) | Built: `factoryd -store=postgres` → `internal/workorder/pgstore` (pgx, ADR-0016); in-memory stays default |
| Kill switch / flags | flagd synced from S3 (ADR-0012) | flagd reading `deploy/flags/*.json` | Exists |
| Agent runner | Strands agent on AgentCore Runtime (ADR-0006, ADR-0010) | Strands agent in a plain Docker container, HTTP entrypoint, workspace volume | Built: `factoryd -agent=http` → `internal/agenthttp` (clone, agent, push, PR); fake stays default |
| Model access | AgentCore Gateway + Bedrock, LiteLLM for other providers (ADR-0009) | `FACTORY_MODEL_PROVIDER=anthropic` (API key, held for the implementing agent by `model-gateway`, [ADR-0031](ADR-0031-local-model-gateway.md)) or `ollama` (host Ollama) | Config exists |
| Tools / MCP | AgentCore Gateway | In-process Strands tools; MCP servers in Compose when needed | In-process tools exist |
| CI checks | Buildkite on EKS (ADR-0011) | Runs `verification_command` in a container against the agent's commit; GitHub Actions status read when present | Built: `factoryd -ci=container` → `internal/cicontainer` + `ci-runner`; fake stays default |
| Risk score | In-house risk service (P07) | Same service in Compose; rules-only v0 | Fake |
| Lander / merge queue | Factory serial queue; native GitHub queue adapter where the org is on Enterprise Cloud (ADR-0008) | Factory serial queue against github.com: update branch → wait for required checks → merge | Fake |
| Audit sink | Firehose → S3 Object Lock (P09) | Append-only JSONL file or Postgres table, hash-chained | Fake (logs) |
| Policy (Cedar) | AgentCore Policy / Amazon Verified Permissions + in-house evaluator (ADR-0003, P09) | In-house evaluator only (Cedar Go library), same policy files | Missing |
| Telemetry | OTel → CloudWatch / AgentCore Observability | OTel Collector → Jaeger/Prometheus (or console) in Compose | Missing |
| Events | EventBridge | Direct API calls and GitHub webhooks via a tunnel (optional) | n/a |
| Identity | AgentCore Identity, IAM session tags, GitHub App per agent | GitHub App (or fine-grained token) for the local factory | Missing |
| Isolation | AgentCore microVM | Plain Docker: no host mounts except the workspace, non-root, dropped capabilities, egress only to forge and model | Missing |
| Run page / dashboard | Factory Console v1 web app on EKS behind SSO, on the `/v1` read model (ADR-0015) | Factory Console: embedded pages in factoryd (v0), then the same web app in Compose (v1); links to Temporal UI, Jaeger, optional Grafana | Planned (local-profile step 14) |
| Infrastructure as code | CDK recommended (ADR-0013, Proposed) | None: `docker compose` only | n/a |

### Rules
1. AWS SDKs (`aws-sdk-go-v2`, `boto3`, `bedrock-agentcore`) are imported only in `aws` adapter packages.
2. Model providers are explicit configuration. Unset or unknown providers fail closed. Nothing falls back to Bedrock.
3. The `local` profile may hold an Anthropic API key in the agent's environment. This is the one exception to the
   gateway-only rule (ADR-0009, P08-D02). It is not allowed in `aws`.
4. Contracts stay identical across profiles: Work Order schema, audit event schema, Cedar policies, flag definitions.
5. "Fully local" still needs internet for github.com and the Anthropic API. Fully offline means Ollama plus fakes for the Lander.

> **Amended by [ADR-0031](ADR-0031-local-model-gateway.md) (2026-12-28), rule 3:** the implementing agent no longer holds
> the Anthropic API key. A local model gateway holds it and forwards only `POST /v1/messages`; the agent gets a
> placeholder. The frontier service keeps its own key.

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| **Local profile behind existing ports** | No workflow changes; fast inner loop; zero cloud cost to evaluate; forces clean adapter boundaries | Two adapter sets to maintain; local isolation is weaker than microVMs | **Chosen** |
| LocalStack / AWS emulators | Reuses AWS adapters | AgentCore and Bedrock are not emulated; ties local to AWS APIs; licensing for some services | Does not remove the AWS dependency |
| Fakes only (status quo) | Already built | Never exercises a real agent, repo, CI or merge | Cannot evaluate the factory |
| Make OSS on Kubernetes the production target too | One design | Contradicts production-on-AWS; reopens one-way doors ADR-0006, ADR-0009 | Out of scope (see open question 1) |

## Consequences
- **Positive:** The factory can be built and demoed before AWS accounts exist (W0 slice 1 no longer waits for ADR-0013).
  Adapter boundaries become enforced, not just documented.
- **Negative / costs:** A second adapter for each port. Local Ollama models land fewer changes than frontier models, so
  FactoryBench (ADR-0005) results are reported per provider and never mixed.
- **Risks and mitigations:**
  - Plain Docker is not a security boundary for hostile code → local runs only trusted repos; gVisor/Kata/microVM option
    before the first untrusted repo (revisit trigger).
  - Profiles drift → shared contract tests run against both adapter sets; the e2e suite runs on the local profile in CI.
  - API key in the agent's environment → local only, read from a git-ignored `.env`, never logged; budget guard still
    enforced after every step.

## Fitness function
- A CI job with no AWS credentials and egress to `*.amazonaws.com` blocked runs `make test`, `make test-e2e` and the
  Compose demo green.
- Import guards fail the build when an AWS SDK is imported outside adapter packages (depguard for Go, import-linter for Python).
- Time from `git clone` to a first landed demo change on the local profile ≤ 30 minutes, following `platform/01-local-profile.md`.

## Open questions
1. **How much open source in production?** Production is AWS and "mostly open source". Do AgentCore Runtime, AgentCore
   Gateway and Bedrock stay (ADR-0006, ADR-0009, P03-D07, P04-D01, P08-D02), or do agents run on EKS with LiteLLM and
   the Anthropic API? If AgentCore goes, ADR-0013's main argument for CDK goes with it.
2. ~~Which Ollama model is the local default?~~ Resolved 2026-12-11: `gemma4:latest` (~6 GB). `llama3.1:8b` was tried first and dropped: in the
   containerized smoke test it called the file tools, then reported a version that was not in the file; gemma4 answered correctly.
   Expect a lower land rate than frontier models; override with `FACTORY_MODEL_ID` for larger coder models.
   Revised 2026-12-11: `qwen3.8:27b` (~17 GB). In the first live end-to-end run gemma4 dropped a trailing newline and its
   Auto-Fix changed nothing (failed closed); qwen3.8:27b landed the same Work Order. `FACTORY_MODEL_PROVIDER=anthropic`
   stays the frontier option, priced per model: plan and review default to `claude-opus-5-6` (requires 30-day data
   retention), implementing with `anthropic` defaults to `claude-sonnet-5-6`; `claude-opus-5-5`,
   `claude-sonnet-5-5` and `claude-haiku-5-5` stay selectable.

## History
- 2026-12-28: Amended by ADR-0031 (local model gateway): model access row updated and note added under rule 3.
- 2026-12-11: Proposed. Amends ADR-0001, 0002, 0003, 0005, 0006, 0007, 0009, 0010, 0011, 0012, 0013 for the
  `local` profile, and ADR-0008 (merge queue) for both profiles. ADR-0004 unchanged.
- 2026-12-11: Local Ollama default changed from gemma4:latest to qwen3.8:27b after the first live run.
- 2026-12-20: Local Temporal persistence is the Temporal CLI's embedded SQLite on a project-scoped named volume, the local equivalent of Postgres-backed Temporal (production stays Aurora PostgreSQL, ADR-0007). Two-way door: local-only, swappable for Postgres without contract changes. Fitness function: restart Temporal during an `awaiting-human` run; the run resumes and lands (spec S49, row 4).
- 2026-12-23: models split by role (#315). Plan and review (frontier) default to claude-opus-5-6, previously
  claude-sonnet-5-5: only those stages double in list price per token ($4 / $20 against $2 / $10 per million), and they
  require 30-day data retention; a zero-retention organization can set claude-opus-5-5 (same price). The `anthropic`
  default used for implementing is claude-sonnet-5-6 (same price as 5.5). The hybrid implement stage stays local Ollama
  (ADR-0026). Two-way door.
