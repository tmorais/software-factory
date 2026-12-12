# Decision Log

Single index of every decision in this repository. Generated from pillar tables and ADR headers;
regenerate after any change (`python3 scripts/build_decision_log.py`). Do not edit by hand.

**Totals:** 85 pillar decisions · 19 cross-cutting ADRs · 29 one-way doors (Council approval) · 7 experimental bets · 3 superseded

## Cross-cutting ADRs

| ADR | Status | Door | Revisit trigger |
|---|---|---|---|
| [ADR-0001 — AI-DLC is the plan contract, not the factory runtime](../decisions/ADR-0001-aidlc-as-plan-contract.md) | Proposed | One-way | AI-DLC ships a headless/server control plane with multi-tenant scheduling; or H2 is killed |
| [ADR-0002 — Standardize contracts, not harnesses](../decisions/ADR-0002-harness-neutral-contracts.md) | Proposed | Two-way | H9 kill criterion; or one harness exceeds 80% of factory-mode runs for 2 quarters |
| [ADR-0003 — Policy gates replace human gates only for chartered work classes](../decisions/ADR-0003-policy-gates-for-lights-out.md) | Proposed | One-way | Any Sev1/Sev2 attributed to a policy-gated change; or green-lane change failure rate > human baseline for 4 weeks |
| [ADR-0004 — Delivery capacity is a precondition for each autonomy step](../decisions/ADR-0004-delivery-capacity-before-autonomy.md) | Proposed | Two-way | Merge queue p90 wait > 30 min for 2 consecutive weeks; or median land time +25% vs. baseline |
| [ADR-0005 — Model selection is driven by an internal benchmark](../decisions/ADR-0005-internal-benchmark-for-model-selection.md) | Proposed | Two-way | H5 kill criterion (internal ranking equals public for 2 quarters) |
| [ADR-0006 — Hybrid substrate by plane](../decisions/ADR-0006-hybrid-substrate-by-plane.md) | Proposed | One-way | EKS platform ops > 15% of Factory Platform capacity for 2 quarters; or AgentCore lacks a capability needed by a chartered class |
| [ADR-0007 — Temporal as the durable orchestration engine](../decisions/ADR-0007-temporal-durable-orchestration.md) | Proposed | One-way | Temporal operations > 3 FTE; or workflow availability < 99.9% for a quarter (then evaluate Temporal Cloud) |
| [ADR-0008 — GitHub Enterprise as SCM; merge-queue strategy for a mixed repo topology](../decisions/ADR-0008-github-enterprise-and-merge-queue.md) | Proposed | One-way | Native merge queue p90 > 30 min on a monorepo after traffic shaping; or submitqueue pilot shows ≥ 30% land-time gain |
| [ADR-0009 — Split model gateway: AgentCore Gateway + LiteLLM](../decisions/ADR-0009-split-model-gateway.md) | Proposed | Two-way | Non-Bedrock traffic < 5% for 2 quarters (retire LiteLLM); or attribution gaps > 2% of spend |
| [ADR-0010 — Strands Agents for every factory-mode agent](../decisions/ADR-0010-strands-agents-for-factory-mode.md) | Experimental (12-week parity test) | Two-way, | H11 kill criterion |
| [ADR-0011 — Buildkite agents on EKS, Bazel remote cache and execution for monorepos](../decisions/ADR-0011-buildkite-on-eks-with-bazel.md) | Proposed | Two-way | CI queue p90 > 10 min at peak; or build metadata residency requirement rules out a SaaS control plane |
| [ADR-0012 — Open-source delivery: Argo CD, Argo Rollouts, OpenFeature + flagd](../decisions/ADR-0012-open-source-delivery-and-kill-switch.md) | Proposed | Two-way | Kill-switch drill > 2 min to effect; or rollback rate of factory changes > 0.6% |
| [ADR-0013 — Infrastructure as code tool for the factory landing zone](../decisions/ADR-0013-iac-tool.md) | Proposed | One-way | An AgentCore capability needed by a chartered class is not expressible in the chosen tool within 30 days of GA; or IaC change lead time p90 > 1 day for 2 consecutive months |
| [ADR-0014 — Local-first factory: full loop on Docker and open source, AWS optional](../decisions/ADR-0014-local-first-aws-optional.md) | Proposed | Two-way | First untrusted repository run locally (isolation); or local and aws profiles diverge on a contract (Work Order, audit schema, Cedar policy) |
| [ADR-0015 — Factory Console: one run read model, one console for both profiles (no Backstage)](../decisions/ADR-0015-factory-console-and-run-read-model.md) | Proposed | Two-way | Engineers need a second tool to answer "what happened to this Work Order" in > 20% of debugging sessions; or the console needs portal features (catalog, plugins from other teams) that a standalone web app cannot reasonably provide |
| [ADR-0016 — pgx v5 for the local Postgres Work Order store](../decisions/ADR-0016-pgx-postgres-work-order-store.md) | Proposed | Two-way | A second Postgres-backed adapter (audit sink, step 8) needs something pgx does not give, or `database/sql` portability becomes a requirement (e.g. a non-Postgres store) |
| [ADR-0017 — DynamoDB as the NoSQL alternative for the Work Order store and audit index](../decisions/ADR-0017-dynamodb-nosql-alternative-for-the-store.md) | Proposed | Two-way | The aws-profile milestone (first `factory-control` store provisioned); or a console filter that Postgres serves with an index but DynamoDB would need a new GSI or a scan; or a multi-Region active-active requirement for the control plane |
| [ADR-0018 — Cedar Go as the in-process policy evaluator; policy files as single source of truth](../decisions/ADR-0018-cedar-go-in-process-policy-gate.md) | Proposed | Two-way | The `aws` profile's Verified Permissions disagrees with the in-process result on the same policy set and request; or Cedar Go lags a Cedar language feature the policies need (schema validation, `isEmpty`, extensions) |
| [ADR-0019 — OpenTelemetry SDKs, Collector and Jaeger as the local-profile telemetry stack, opt-in by environment](../decisions/ADR-0019-opentelemetry-collector-and-jaeger-local.md) | Proposed | Two-way | Jaeger in-memory storage loses traces someone needs after a restart (add a durable store or Grafana Tempo); or the OTel Go or Python SDKs add more than one major version of churn per quarter |

## Pillar decisions

| ID | Decision | Status | Door | Confidence | Revisit when |
|---|---|---|---|---|---|
| [P01-D01](../pillars/P01-operating-model-and-tenancy.md) | Three-level tenancy: Org → Team (= AI-DLC space) → Project (= repo/service) | Proposed | One-way | High | Monorepo with >50 teams per repo breaks the mapping |
| [P01-D02](../pillars/P01-operating-model-and-tenancy.md) | Tenant-owned config is a fixed file set in repo (`.factory/` + AGENTS.md + AI-DLC `memory/`) | Proposed | Two-way | High | >20% of tenants request out-of-repo config |
| [P01-D03](../pillars/P01-operating-model-and-tenancy.md) | Factory runs as an internal product with SLOs, roadmap and monthly business review | Proposed | Two-way | High | — |
| [P01-D04](../pillars/P01-operating-model-and-tenancy.md) | Hub-and-spoke org: Factory Platform (hub), builder teams (spokes), frontier task force | Proposed | Two-way | Medium | Builder-team contributions < 30% of factory changes after 2 quarters |
| [P01-D05](../pillars/P01-operating-model-and-tenancy.md) | Platform interface: Factory API first, UI second; CLI and harness are clients | Proposed | One-way | Medium | — |
| [P02-D01](../pillars/P02-workflow-and-method-aidlc.md) | AI-DLC is the org's plan method; plan output compiles into a Work Order | Proposed | One-way | High | H2 killed |
| [P02-D02](../pillars/P02-workflow-and-method-aidlc.md) | Work class → AI-DLC profile mapping (table below) is the default; teams may raise, not lower, ceremony | Proposed | Two-way | Medium | Rework or design-approval metrics red for a class |
| [P02-D03](../pillars/P02-workflow-and-method-aidlc.md) | Chartered lights-out classes run as factory playbooks, not via the AI-DLC conductor | Proposed | One-way | Medium | AI-DLC adds class-scoped policy gates natively |
| [P02-D04](../pillars/P02-workflow-and-method-aidlc.md) | Org distribution: pinned AI-DLC version per quarter, org plugin for company stages/sensors | Proposed | Two-way | High | Upstream release cadence breaks contract tests twice in a quarter |
| [P02-D05](../pillars/P02-workflow-and-method-aidlc.md) | Mob Elaboration is mandatory for Feature/Enterprise intents above a size threshold | Experimental | Two-way | Medium | Design approval time worsens >20% |
| [P03-D01](../pillars/P03-harness-and-agent-runtime.md) | Two modes: interactive (engineer's machine/cloud IDE) and factory (managed runtime) | Proposed | One-way | High | — |
| [P03-D02](../pillars/P03-harness-and-agent-runtime.md) | Factory runtime tiers by job shape (table below) | Proposed | Two-way | Medium | Cost/agent-hour or cold-start SLO breached 2 months |
| [P03-D03](../pillars/P03-harness-and-agent-runtime.md) | Harness certification suite against the six contracts; factory mode runs ≥2 certified harnesses | Superseded | Two-way | Medium | Superseded by ADR-0010; certification kept for interactive mode |
| [P03-D04](../pillars/P03-harness-and-agent-runtime.md) | Devpod images per golden path, built once, used in inner loop, factory and CI | Proposed | One-way | High | — |
| [P03-D05](../pillars/P03-harness-and-agent-runtime.md) | Orchestration on Step Functions (standard) with EventBridge; no custom workflow engine | Superseded | Two-way | Medium | Superseded by ADR-0007 (Temporal) |
| [P03-D06](../pillars/P03-harness-and-agent-runtime.md) | Read-only agents (review, triage) use AgentCore Harness with `allowedTools`; write agents use packaged harnesses | Superseded | Two-way | Medium | Superseded by ADR-0010 (Strands everywhere) |
| [P03-D07](../pillars/P03-harness-and-agent-runtime.md) | Hybrid substrate: AgentCore for the agent plane, EKS for open-source control and build services (ADR-0006); `aws` profile only, local runs Docker (ADR-0014) | Proposed | One-way | High | EKS toil > 15% of Factory Platform capacity |
| [P03-D08](../pillars/P03-harness-and-agent-runtime.md) | Temporal on EKS orchestrates every loop, playbook and campaign (ADR-0007) | Proposed | One-way | Medium | Temporal ops > 3 FTE or availability < 99.9% |
| [P03-D09](../pillars/P03-harness-and-agent-runtime.md) | All factory-mode agents built on Strands Agents with a shared factory agent kit (ADR-0010) | Experimental | Two-way | Medium | H11 kill criterion |
| [P04-D01](../pillars/P04-model-gateway-and-selection.md) | One model entry point: AgentCore Gateway for Bedrock and tools; LiteLLM behind it only for non-Bedrock providers (ADR-0009); `aws` profile only, local calls Anthropic API or Ollama directly (ADR-0014) | Proposed | One-way | High | Non-Bedrock traffic < 5% for 2 quarters (retire LiteLLM) |
| [P04-D02](../pillars/P04-model-gateway-and-selection.md) | Three interactive tiers ($/$$/$$$); tier-up via manager approval with auto-expiry | Proposed | Two-way | Medium | H8 killed |
| [P04-D03](../pillars/P04-model-gateway-and-selection.md) | Factory mode: default model per work class × language from FactoryBench Pareto frontier | Proposed | Two-way | Medium | H5 killed |
| [P04-D04](../pillars/P04-model-gateway-and-selection.md) | Ordered fallback chains per tier with circuit breaking; no silent downgrade below tier floor | Proposed | Two-way | High | — |
| [P04-D05](../pillars/P04-model-gateway-and-selection.md) | Prompt caching and context compaction are harness certification requirements | Proposed | Two-way | High | — |
| [P05-D01](../pillars/P05-context-knowledge-and-skills.md) | AI-DLC rule chain is the single rules system; AGENTS.md points to it | Proposed | One-way | High | — |
| [P05-D02](../pillars/P05-context-knowledge-and-skills.md) | Org Context Graph: service catalog + ownership + dependency graph + codekb summaries, exposed via MCP | Proposed | One-way | Medium | Context precision metric does not improve within 2 quarters |
| [P05-D03](../pillars/P05-context-knowledge-and-skills.md) | Skills live in repo folders (`SKILL.md`), are registered in AgentCore Agent Registry, and pass a regression suite before promotion | Proposed | Two-way | Medium | — |
| [P05-D04](../pillars/P05-context-knowledge-and-skills.md) | Three skill scopes: global (platform), domain (language/framework), team; team skills cannot override global security skills | Proposed | Two-way | High | — |
| [P05-D05](../pillars/P05-context-knowledge-and-skills.md) | Meetings/chats ingestion is opt-in per team and excluded from factory-mode contexts by default | Proposed | Two-way | Medium | Privacy review outcome |
| [P06-D01](../pillars/P06-verification-loops.md) | Loop placement policy (table below) is normative; moving a check later needs a waiver | Proposed | Two-way | High | — |
| [P06-D02](../pillars/P06-verification-loops.md) | One CLI `factory validate --fix` wraps per-language checks and AI-DLC sensors; same image as CI | Proposed | Two-way | High | — |
| [P06-D03](../pillars/P06-verification-loops.md) | Self-healing CI: classifier → runbook → fixer agent → independent verifier agent; infra failures routed to humans | Proposed | Two-way | Medium | H7 killed |
| [P06-D04](../pillars/P06-verification-loops.md) | AI Review harness: read-only, fixed time budget, 3 saved stages, changed-lines filter, severity calibrated on labeled history | Proposed | Two-way | Medium | Addressed-rate < 50% for 4 weeks |
| [P06-D05](../pillars/P06-verification-loops.md) | No numeric confidence scores shown to engineers until calibrated (Brier score target met) | Proposed | Two-way | High | Calibration target met |
| [P06-D06](../pillars/P06-verification-loops.md) | Mutation testing on changed code for chartered lights-out classes | Experimental | Two-way | Low | Cost per PR > threshold with no escaped-defect benefit |
| [P07-D01](../pillars/P07-landing-release-and-delivery-capacity.md) | Risk score v1 = explainable model over change features + Context Graph blast radius | Proposed | One-way | Medium | Green-lane CFR > human baseline 4 weeks |
| [P07-D02](../pillars/P07-landing-release-and-delivery-capacity.md) | Green lane: opt-in per project, policy-gated (ADR-0003), commit-bound, re-checked at approval | Proposed | One-way | Medium | Same as D01 |
| [P07-D03](../pillars/P07-landing-release-and-delivery-capacity.md) | Merge queue with priority classes, peak traffic shaping and batched main verification | Proposed | Two-way | High | Queue p90 > 30 min |
| [P07-D04](../pillars/P07-landing-release-and-delivery-capacity.md) | Self-repairing main: auto-revert first, auto-repair second, within 15 minutes of red main | Proposed | Two-way | Medium | False revert rate > 2% |
| [P07-D05](../pillars/P07-landing-release-and-delivery-capacity.md) | Progressive delivery for all factory-landed changes: canary + automated rollback on SLO burn | Proposed | One-way | High | — |
| [P07-D06](../pillars/P07-landing-release-and-delivery-capacity.md) | Capacity model and gate per autonomy step (ADR-0004) | Proposed | One-way | High | — |
| [P07-D07](../pillars/P07-landing-release-and-delivery-capacity.md) | Merge queue by topology: GitHub native queue everywhere; `submitqueue` pilot on one monorepo in W2 (ADR-0008) | Proposed | Two-way | Medium | Pilot shows ≥ 30% land-time gain → adopt for monorepos |
| [P07-D08](../pillars/P07-landing-release-and-delivery-capacity.md) | Delivery on Argo CD (pull) + Argo Rollouts canaries; factory holds no prod deploy credentials (ADR-0012) | Proposed | One-way | High | Rollback rate > 0.6% |
| [P08-D01](../pillars/P08-security-and-agent-identity.md) | Agent-as-principal: each factory agent has a workload identity per tenant; acts *on behalf of* a requester | Proposed | One-way | High | — |
| [P08-D02](../pillars/P08-security-and-agent-identity.md) | All tool and model access through AgentCore Gateway; Cedar policy per tool × work class × autonomy level; local-profile exception in ADR-0014 | Proposed | One-way | High | — |
| [P08-D03](../pillars/P08-security-and-agent-identity.md) | Sandboxed execution: microVM/devpod per session, egress allow-list, no prod credentials in build sessions | Proposed | One-way | High | — |
| [P08-D04](../pillars/P08-security-and-agent-identity.md) | Prompt-injection containment: untrusted-input tagging, tool-call interceptors, no write tools in sessions that read untrusted web content | Proposed | Two-way | Medium | Red-team bypass found |
| [P08-D05](../pillars/P08-security-and-agent-identity.md) | Agent commits are signed by the agent principal; provenance (SLSA-style) attached to every artefact | Proposed | One-way | High | — |
| [P08-D06](../pillars/P08-security-and-agent-identity.md) | Hard-forbidden actions for agents regardless of class (list below) enforced in policy | Proposed | One-way | High | — |
| [P09-D01](../pillars/P09-governance-audit-and-policy.md) | Four governance layers: Charter → Policy-as-code → Evidence → Assurance | Proposed | One-way | High | — |
| [P09-D02](../pillars/P09-governance-audit-and-policy.md) | Unified audit schema = AI-DLC event taxonomy + factory events, keyed by Work Order and commit SHA | Proposed | One-way | High | — |
| [P09-D03](../pillars/P09-governance-audit-and-policy.md) | Audit evidence stored immutably outside the repo (repo copy remains for developer UX) | Proposed | One-way | High | — |
| [P09-D04](../pillars/P09-governance-audit-and-policy.md) | Policy changes: two-person review, policy test suite, staged rollout, 7-day shadow evaluation | Proposed | Two-way | High | — |
| [P09-D05](../pillars/P09-governance-audit-and-policy.md) | Weekly human sampling audit of policy-approved changes (5% initial, risk-weighted) | Proposed | Two-way | Medium | 3 clean quarters → 2% |
| [P10-D01](../pillars/P10-observability-and-telemetry.md) | OpenTelemetry GenAI conventions are the telemetry contract for all harnesses and services | Proposed | One-way | High | — |
| [P10-D02](../pillars/P10-observability-and-telemetry.md) | Run page per Work Order: timeline, prompts/tool calls (redacted), cost, verdicts, links to audit | Proposed | Two-way | High | — |
| [P10-D03](../pillars/P10-observability-and-telemetry.md) | Factory SLOs: availability of loops, verdict latency, queue waits; error budgets gate factory releases | Proposed | Two-way | Medium | — |
| [P10-D04](../pillars/P10-observability-and-telemetry.md) | Signal-to-Work-Order routing for chartered signals (CVE feed, flaky detector, SLO burn with known runbook) | Proposed | Two-way | Medium | False Work Orders > 10% |
| [P10-D05](../pillars/P10-observability-and-telemetry.md) | Costly-run detector with automated fix suggestions (context size, loops, retries) | Experimental | Two-way | Low | No cost reduction after 1 quarter |
| [P10-D06](../pillars/P10-observability-and-telemetry.md) | One read-only run read model on the Factory API feeds every run page and dashboard, rendered by one Factory Console in both profiles: embedded pages in factoryd (v0), then a standalone web app (v1); no Backstage (ADR-0015) | Proposed | Two-way | Medium | A second tool is needed to explain a Work Order in more than 20% of debugging sessions |
| [P11-D01](../pillars/P11-metrics-and-guardrails.md) | North star: **lead time from approved plan to production** for factory work, with change failure rate as paired guardrail | Proposed | Two-way | Medium | Leadership chooses a different unit of value (Q1) |
| [P11-D02](../pillars/P11-metrics-and-guardrails.md) | Phase scorecard of success/guardrail pairs (table below); a red guardrail blocks "win" claims | Proposed | Two-way | High | — |
| [P11-D03](../pillars/P11-metrics-and-guardrails.md) | DORA extended with AI-native indicators, split by origin (human / assisted / agent / lights-out) | Proposed | Two-way | High | — |
| [P11-D04](../pillars/P11-metrics-and-guardrails.md) | SPACE/DX quarterly survey with fixed core items; trust-in-AI and cognitive-load items added | Proposed | Two-way | High | — |
| [P11-D05](../pillars/P11-metrics-and-guardrails.md) | Monthly Factory Business Review; quarterly pillar review against fitness functions | Proposed | Two-way | High | — |
| [P12-D01](../pillars/P12-finops-and-token-economics.md) | Unit economics metric: fully loaded cost per landed change (models + runtime + CI), per class | Proposed | Two-way | High | — |
| [P12-D02](../pillars/P12-finops-and-token-economics.md) | Budgets at team level (showback in W0–W1, chargeback from W2); individuals have soft limits only | Proposed | Two-way | Medium | H8 killed |
| [P12-D03](../pillars/P12-finops-and-token-economics.md) | Per-run hard caps by class (time + $), enforced at gateway; circuit breaker on loop detection | Proposed | Two-way | High | — |
| [P12-D04](../pillars/P12-finops-and-token-economics.md) | Central experimentation pool, not charged to teams | Proposed | Two-way | High | — |
| [P12-D05](../pillars/P12-finops-and-token-economics.md) | "Budget-free" lane for chartered lights-out classes, funded centrally, capped by platform | Experimental | Two-way | Medium | Central pool overruns 2 months |
| [P13-D01](../pillars/P13-self-improvement-loops.md) | Paper-cut skill in every certified harness; auto-grouping and routing to owner queues | Proposed | Two-way | High | Noise > 50% of filed items |
| [P13-D02](../pillars/P13-self-improvement-loops.md) | Two-tier rule learning: AI-DLC captures human corrections (team/project); adversarial replay promotes org-wide rules | Proposed | Two-way | Medium | Replay catch rate does not improve in 2 quarters |
| [P13-D03](../pillars/P13-self-improvement-loops.md) | Every fix to a paper cut or rule is verified on the original case plus ≥3 look-alikes | Proposed | Two-way | High | — |
| [P13-D04](../pillars/P13-self-improvement-loops.md) | FactoryBench (ADR-0005) also benchmarks harness defaults, skills and prompts, not only models | Proposed | Two-way | Medium | — |
| [P13-D05](../pillars/P13-self-improvement-loops.md) | Regression gate: changes to skills, rules or harness defaults must not lower replay or benchmark scores | Proposed | Two-way | Medium | Gate blocks > 20% of legitimate changes |
| [P14-D01](../pillars/P14-adoption-and-change.md) | One AI Champion per team, 20% protected time, trained as forward-deployed factory engineer | Proposed | Two-way | High | Champion attrition > 25%/year |
| [P14-D02](../pillars/P14-adoption-and-change.md) | Playbook catalog (below) is the unit of enablement; each playbook has an owner, steps, duration and a success metric | Proposed | Two-way | High | — |
| [P14-D03](../pillars/P14-adoption-and-change.md) | Ways of working: Bolts and Mob Elaboration for Feature work; sprint ceremonies optional for factory-heavy teams | Experimental | Two-way | Medium | Predictability or DX scores drop |
| [P14-D04](../pillars/P14-adoption-and-change.md) | Role evolution: engineer ladders add "factory leverage" competencies; PM/Design gain spec-authoring expectations | Proposed | One-way | Medium | — |
| [P14-D05](../pillars/P14-adoption-and-change.md) | Skill preservation: monthly "manual review" rotations and design reviews without AI pre-read for senior ICs | Experimental | Two-way | Low | No measurable skill signal after 2 quarters |
| [P15-D01](../pillars/P15-autonomy-charter-lights-out.md) | Five autonomy levels A0–A4 (below) | Proposed | One-way | High | — |
| [P15-D02](../pillars/P15-autonomy-charter-lights-out.md) | First five chartered classes (below), each with entry criteria | Proposed | Two-way | Medium | H3 or class-specific kill criterion |
| [P15-D03](../pillars/P15-autonomy-charter-lights-out.md) | Promotion is evidence-based, one level at a time, minimum dwell time per level | Proposed | Two-way | High | — |
| [P15-D04](../pillars/P15-autonomy-charter-lights-out.md) | Automatic demotion on guardrail breach; global and per-class kill switch | Proposed | One-way | High | — |
| [P15-D05](../pillars/P15-autonomy-charter-lights-out.md) | Decision rights: Council promotes to A3/A4; pillar lead promotes to A1/A2; any SRE on-call can kill | Proposed | One-way | High | — |
