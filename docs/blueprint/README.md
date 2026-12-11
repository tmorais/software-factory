# Software Factory on AWS — Decision Repository

> A living set of decision records for building an AI-native **software factory** at BigTech scale,
> combining Uber's factory-engineering model (PortCon 2026) with AWS **AI-DLC** (aidlc-workflows v2.12)
> as the method layer, running on AWS primitives.

**Status:** v0.2 — Proposed baseline with platform build stack · **Owner:** VP Engineering (sponsor), Director Factory Platform (accountable)
**Scope decisions locked:** generic BigTech (no regulatory overlay) · multi-harness neutral for interactive work · 18-month target = lights-out autonomy for defined work classes · platform hybrid by plane (AgentCore + open source on EKS), Temporal, GitHub Enterprise, Strands factory agents, Buildkite, Argo + flagd.

---

## The answer in one paragraph

Build the factory as **two halves joined by a contract**. The front half is **AI-DLC**: it turns intent into an approved,
traceable plan (spec, units, contracts, NFRs) and keeps team rules, knowledge and audit evidence in the repo. The back
half is a **managed factory platform** modeled on Uber: five verification loops (inner, PR, review, approval, merge),
risk-gated landing, self-healing CI, a model gateway with budgets, an internal benchmark and self-improvement loops,
running on Amazon Bedrock AgentCore, Step Functions, CodeBuild and EKS. The contract between them is a versioned
**Work Order** (intent + plan + policy class). Lights-out autonomy is earned **per work class**, not granted per team,
and only after delivery capacity (CI, merge queue, deploy) is sized for agent-speed traffic.

---

## How to read this repository

| Folder | What it holds | Read it when |
|---|---|---|
| [`00-foundations/`](00-foundations/) | Vision, tenets, the Uber × AI-DLC synthesis, hypotheses to stress-test, the VP question bank | You need the *why* |
| [`pillars/`](pillars/) | 15 Pillar Decision Records (PDRs), one per architectural pillar | You own or challenge a pillar |
| [`decisions/`](decisions/) | Cross-cutting ADRs, templates, and the decision log (single index of every decision ID) | You propose or change a decision |
| [`platform/`](platform/00-build-stack.md) | The build stack: AWS-native and open-source component choices per plane, account topology, request flow (`aws` profile); [`01-local-profile.md`](platform/01-local-profile.md): the same loop on Docker, AWS optional | You build or operate the platform |
| [`roadmap/`](roadmap/) | Implementation waves, dependencies, RACI | You plan, fund or staff the work |
| [`scripts/`](scripts/) | `build_decision_log.py` regenerates the decision log from pillar tables | After any decision change |

### Pillar map

| # | Pillar | Core question it answers | Accountable |
|---|---|---|---|
| P01 | [Operating model & tenancy](pillars/P01-operating-model-and-tenancy.md) | Who owns the *why/what* vs. the *how*? | Dir. Factory Platform |
| P02 | [Workflow & method (AI-DLC)](pillars/P02-workflow-and-method-aidlc.md) | How does intent become an approved, executable plan? | Head of Engineering Excellence |
| P03 | [Harness & agent runtime](pillars/P03-harness-and-agent-runtime.md) | Where do agents run, and how do we stay harness-neutral? | Factory Platform |
| P04 | [Model gateway & selection](pillars/P04-model-gateway-and-selection.md) | Which model runs which task, at what cost, with what fallback? | ML Platform |
| P05 | [Context, knowledge & skills](pillars/P05-context-knowledge-and-skills.md) | What does an agent know, and who curates it? | Developer Experience |
| P06 | [Verification loops](pillars/P06-verification-loops.md) | Which check runs in which loop? | Code Validation / CI |
| P07 | [Landing, release & delivery capacity](pillars/P07-landing-release-and-delivery-capacity.md) | How does a change reach production safely at agent speed? | Code Infrastructure |
| P08 | [Security & agent identity](pillars/P08-security-and-agent-identity.md) | What can an agent touch, as whom, and how do we contain it? | Security Engineering |
| P09 | [Governance, audit & policy](pillars/P09-governance-audit-and-policy.md) | How do we prove what happened and enforce what may happen? | Architecture & Risk Council |
| P10 | [Observability & factory telemetry](pillars/P10-observability-and-telemetry.md) | Can we see every run, step, token and decision? | SRE / Production Eng |
| P11 | [Metrics & guardrails](pillars/P11-metrics-and-guardrails.md) | How do we know it works, and what must not get worse? | Eng. Effectiveness |
| P12 | [FinOps & token economics](pillars/P12-finops-and-token-economics.md) | Who pays, how much, and what stops runaway spend? | FinOps |
| P13 | [Self-improvement loops](pillars/P13-self-improvement-loops.md) | How does the factory get better without heroics? | Factory Platform |
| P14 | [Adoption & change](pillars/P14-adoption-and-change.md) | How do 10k+ engineers change how they work? | Eng. Enablement |
| P15 | [Autonomy charter (lights-out)](pillars/P15-autonomy-charter-lights-out.md) | Which work runs without humans, under what conditions? | VP Engineering |

### Cross-cutting ADRs

| ADR | Title | Status |
|---|---|---|
| [ADR-0001](decisions/ADR-0001-aidlc-as-plan-contract.md) | AI-DLC is the plan contract, not the factory runtime | Proposed |
| [ADR-0002](decisions/ADR-0002-harness-neutral-contracts.md) | Standardize contracts (AGENTS.md, skills, MCP, hooks), not harnesses | Proposed |
| [ADR-0003](decisions/ADR-0003-policy-gates-for-lights-out.md) | Policy gates replace human gates only for chartered work classes | Proposed |
| [ADR-0004](decisions/ADR-0004-delivery-capacity-before-autonomy.md) | Delivery capacity is a precondition for each autonomy step | Proposed |
| [ADR-0005](decisions/ADR-0005-internal-benchmark-for-model-selection.md) | Model selection is driven by an internal benchmark, not public leaderboards | Proposed |
| [ADR-0006](decisions/ADR-0006-hybrid-substrate-by-plane.md) | Hybrid substrate: AgentCore for agents, EKS for open-source services | Proposed |
| [ADR-0007](decisions/ADR-0007-temporal-durable-orchestration.md) | Temporal on EKS orchestrates every loop and playbook | Proposed |
| [ADR-0008](decisions/ADR-0008-github-enterprise-and-merge-queue.md) | GitHub Enterprise; merge queue by repo topology, submitqueue pilot | Proposed |
| [ADR-0009](decisions/ADR-0009-split-model-gateway.md) | Split gateway: AgentCore Gateway + LiteLLM for non-Bedrock models | Proposed |
| [ADR-0010](decisions/ADR-0010-strands-agents-for-factory-mode.md) | Strands Agents for every factory-mode agent (12-week parity test) | Experimental |
| [ADR-0011](decisions/ADR-0011-buildkite-on-eks-with-bazel.md) | Buildkite agents on EKS with Bazel remote cache and execution | Proposed |
| [ADR-0012](decisions/ADR-0012-open-source-delivery-and-kill-switch.md) | Argo CD, Argo Rollouts and OpenFeature + flagd for delivery and kill switches | Proposed |
| [ADR-0013](decisions/ADR-0013-iac-tool.md) | AWS CDK (Go) as the IaC tool for the `aws` profile | Proposed |
| [ADR-0014](decisions/ADR-0014-local-first-aws-optional.md) | Local-first factory: full loop on Docker and open source, AWS optional | Proposed |
| [ADR-0015](decisions/ADR-0015-factory-console-and-run-read-model.md) | Factory Console: one run read model, a thin UI shell per profile | Proposed |

---

## How decisions evolve (the operating rules of this repo)

1. **Every decision has an ID** (`P06-D03`, `ADR-0004`) and appears in [`decisions/decision-log.md`](decisions/decision-log.md).
2. **Status lifecycle:** `Proposed → Experimental → Accepted → Superseded | Retired`. *Experimental* means a time-boxed bet with a kill criterion.
3. **Door type is mandatory.** *One-way* doors (hard to reverse: identity model, audit schema, tenancy boundary) need Architecture & Risk Council approval. *Two-way* doors (model choice, loop thresholds) are owned by the pillar's accountable lead.
4. **Every decision carries a revisit trigger** — a metric threshold, an event, or a date. No trigger, no acceptance.
5. **Fitness functions over opinions.** Each pillar lists measurable fitness functions; a decision that cannot move one is a preference, not architecture.
6. **Change by pull request.** Edit the PDR, bump its version, add a changelog line, update the decision log. Superseded text stays in the file under *History*.
7. **Quarterly review.** Each pillar is re-read against its fitness functions every quarter; any red fitness function forces a decision review.

## Sources

- Uber Engineering, *The Infinite Improbability of Factory Engineering at Uber* (PortCon 2026) — eng.uber.com/slides/portcon/deck.html
- AWS Labs, *aidlc-workflows* (v2.12) — github.com/awslabs/aidlc-workflows, including `docs/reference/01-architecture.md`, `docs/guide/workflow-profiles.md`, `docs/harness-engineering/06-sensors.md`, `08-construction-and-swarm.md`
- AWS, *AI-Driven Development Life Cycle* (DevOps blog) and Amazon Bedrock AgentCore release notes (through Dec 2026)
- AWS, frontier agents (Kiro autonomous agent, AWS Security Agent, AWS DevOps Agent)

Uber figures are as reported in the talk; its phase metrics are labeled illustrative by the speakers. Targets in this repo are proposed baselines to be calibrated in Wave 0.
