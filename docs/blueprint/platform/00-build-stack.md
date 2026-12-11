# Platform Build Stack — AWS-native + Open Source

**Version:** 0.2 · **Owner:** Director Factory Platform · **Status:** Proposed
**Related:** ADR-0006 to ADR-0014, all pillars · **Profile:** `aws` (production). Local: [`01-local-profile.md`](01-local-profile.md)

## The answer

Build the Uber-style platform **hybrid by plane**: AWS-managed services for the agent plane, data, identity and evidence;
open source on EKS for the control, build and delivery planes; and in-house code only where the factory is
differentiated (Work Order, loop logic, risk score, FactoryBench). The blueprint's contracts do not change, so each
component choice below stays replaceable except the three spine decisions: substrate, Temporal and GitHub Enterprise.

### Sourcing rule

| Source | Use when | Examples |
|---|---|---|
| **AWS managed** | No differentiation, high operational risk, deep IAM/KMS integration | AgentCore, Bedrock, EKS, Aurora, S3 Object Lock, CloudWatch |
| **Open source on AWS** | Portability matters, the pattern is proven at Uber scale, or AWS has no equivalent | Temporal, Argo CD/Rollouts, OpenFeature/flagd, LiteLLM, Strands Agents, Cedar |
| **SaaS control plane, self-hosted workers** | Best-in-class tool where the vendor runs only metadata | GitHub Enterprise, Buildkite |
| **Build** | It is the factory's moat | Work Order service, loop workflows, risk score, FactoryBench, Factory API |

## Locked choices (v0.2)

| Decision | Choice | ADR | Door |
|---|---|---|---|
| Compute substrate | Hybrid by plane: AgentCore for agents, EKS for OSS services | ADR-0006 | One-way |
| Durable orchestration | Temporal on EKS (Aurora PostgreSQL persistence) | ADR-0007 | One-way |
| SCM and merge queue | GitHub Enterprise; native merge queue now, evaluate `uber/submitqueue` for monorepos | ADR-0008 | One-way (SCM) / Two-way (queue) |
| Repo topology | Mixed: platform monorepos + long tail of service repos | ADR-0008 | Context |
| Model gateway | Split by role: AgentCore Gateway for tools/MCP and Bedrock; LiteLLM for non-Bedrock models | ADR-0009 | Two-way |
| Factory agents | Strands Agents for every factory-mode agent; harnesses for interactive work only | ADR-0010 | Two-way, with kill criterion |
| CI and build | Buildkite agents on EKS + Bazel remote cache/execution for monorepos | ADR-0011 | Two-way |
| Delivery and kill switch | Argo CD + Argo Rollouts; OpenFeature + flagd for charter flags and kill switches | ADR-0012 | Two-way |
| Policy | Cedar (open source; enforced in AgentCore Policy and an in-house Cedar evaluator) | P09 | One-way |
| Portal | Factory Console web app over the Factory API `/v1` read model (run pages, scorecards); no Backstage (ADR-0015) | P01 / P10 | Two-way |

## Component map by plane

| Plane | Component | Choice | Source | Pillar |
|---|---|---|---|---|
| **Experience** | Interactive harnesses | Claude Code, Kiro, Codex CLI, Cursor, opencode, Copilot (certified, AI-DLC-enabled) | Vendor | P03 |
| | Factory UI | Factory Console web app (Work Orders, run page, scorecards, charter) on the `/v1` read API (ADR-0015) | In-house on EKS | P01, P10 |
| | Factory API | In-house Go service on EKS behind API Gateway | Build | P01 |
| **Control** | Durable workflows (loops, playbooks, campaigns) | Temporal (frontend, history, matching, worker services) | OSS on EKS | P02, P03 |
| | Temporal persistence and visibility | Aurora PostgreSQL | AWS | P03 |
| | Work Order service + compiler (AI-DLC record → Work Order) | In-house | Build | P02 |
| | Events | Amazon EventBridge (GitHub webhooks, CVE findings, SLO alarms) | AWS | P10 |
| | Tenant registry | DynamoDB | AWS | P01 |
| | Charter flags and kill switch | OpenFeature SDKs + flagd (flag source in S3, versioned) | OSS | P15 |
| **Agent** | Factory agents (Auto-Fix, upgrade, CVE, bugfix, review, triage, risk explainer) | Strands Agents, packaged per agent | OSS SDK | P03 |
| | Agent execution | AgentCore Runtime (microVM) and Runtime Instances (heavy, nested virt.) | AWS | P03 |
| | Tool gateway | AgentCore Gateway (MCP targets, interceptors, rate limits) | AWS | P04, P08 |
| | Model access | Bedrock via AgentCore Gateway; LiteLLM on EKS for non-Bedrock providers | AWS + OSS | P04 |
| | Identity | AgentCore Identity + IAM session tags; GitHub App per agent × org | AWS + vendor | P08 |
| | Memory, registry | AgentCore Memory; AgentCore Agent Registry (skills, MCP servers) | AWS | P05 |
| | Policy | Cedar policies in AgentCore Policy; same policy set in in-house evaluator for landing | OSS language + AWS | P08, P09 |
| **Verification & delivery** | Inner loop | `factory validate` CLI in devpod images (ECR) + AI-DLC sensors | Build + OSS | P06 |
| | CI | Buildkite agents on EKS with Karpenter (spot for agent jobs) | SaaS + OSS | P06 |
| | Build acceleration | Bazel remote cache and remote execution (bazel-remote or Buildbarn) for monorepos | OSS on EKS | P06, P07 |
| | Merge queue | GitHub merge queue; `submitqueue` pilot on one monorepo in W2 | Vendor + OSS | P07 |
| | Risk service | In-house (Go) reading diff, Work Order, Context Graph | Build | P07 |
| | Deploy | Argo CD (GitOps) + Argo Rollouts (canary, analysis on CloudWatch/Prometheus metrics) | OSS on EKS | P07 |
| | Security testing | AWS Security Agent; Amazon Inspector for ECR | AWS | P08 |
| **Knowledge** | Context Graph | Amazon Neptune + in-house MCP server | AWS + Build | P05 |
| | Code search | Zoekt (trigram search) behind MCP | OSS on EKS | P05 |
| | Docs and runbooks retrieval | AgentCore Managed Knowledge Base | AWS | P05 |
| | Benchmark | FactoryBench harness on Temporal + Buildkite; scores via AgentCore Evaluations | Build + AWS | P13 |
| **Evidence & telemetry** | Traces | OpenTelemetry (ADOT) → CloudWatch / AgentCore Observability | OSS standard + AWS | P10 |
| | Metrics | Amazon Managed Service for Prometheus + Amazon Managed Grafana | AWS (OSS-compatible) | P10, P11 |
| | Audit | Firehose → S3 Object Lock → Athena | AWS | P09 |
| | Cost | CUR + AgentCore fleet cost + LiteLLM spend logs → Athena | AWS + OSS | P12 |

## Account and cluster topology

| Account (OU) | Runs | Notes |
|---|---|---|
| `factory-control` | EKS: Temporal, Factory API, Factory Console, LiteLLM, risk service, flagd source sync | Multi-AZ; Aurora PostgreSQL; the factory's own SLOs live here |
| `factory-agents` | AgentCore Runtime / Runtime Instances / Gateway / Identity / Memory | No direct internet egress; tools only via Gateway |
| `factory-build` | EKS: Buildkite agents, Bazel cache/exec, FactoryBench runners | Karpenter, spot-heavy; isolated from prod credentials |
| `factory-audit` | S3 Object Lock, Athena, log archive | Write-only from other accounts; separate admins |
| Workload accounts (per env) | Product services; Argo CD agents pull from GitOps repos | Factory never holds prod deploy credentials; Argo pulls |

## Request flow (dependency-upgrade playbook, A3)

1. CVE or upgrade signal → EventBridge → Work Order service creates Work Order (class, autonomy level, budget).
2. Temporal starts `DependencyUpgradeWorkflow`; checks flagd kill switch and charter level.
3. Activity starts a Strands agent on AgentCore Runtime with the golden-path devpod image; tools via AgentCore Gateway (GitHub, Zoekt, Context Graph, Buildkite); model via Bedrock.
4. Agent pushes a branch through its GitHub App; Buildkite runs PR checks; Auto-Fix workflow heals failures (fixer + verifier, Cedar blocks test weakening).
5. Strands review agent posts findings; risk service scores; Cedar policy evaluates green-lane eligibility on the exact SHA.
6. GitHub merge queue lands; Bazel-batched main verification; self-repair workflow reverts on red main.
7. Argo CD syncs; Argo Rollouts canary analyses SLO metrics; auto-rollback on burn.
8. Every step emits OTel spans and audit events keyed by Work Order and SHA.

## What this changes in the blueprint

| Item | Change |
|---|---|
| ADR-0002 (contracts, not harnesses) | Scope narrowed: harness neutrality applies to interactive mode; factory mode standardizes on Strands (ADR-0010) |
| P03-D03 | Superseded: factory mode no longer runs ≥2 harnesses |
| P03-D05 | Superseded by ADR-0007: Temporal replaces Step Functions |
| P03-D06 | Superseded by ADR-0010: all factory agents on Strands, read-only agents use a tool allow-list |
| P04-D01 | Amended by ADR-0009: split gateway |
| P06 reference implementation | Buildkite + Bazel replace CodeBuild |
| P07 reference implementation | GitHub merge queue, submitqueue pilot, Argo CD/Rollouts |
| P15 reference implementation | flagd replaces AppConfig for kill switch |
| New hypotheses | H11 (Strands parity), H12 (Temporal operations cost), H13 (split-gateway attribution) |
| ADR-0014 (local-first) | This document becomes the `aws` profile. A `local` profile (Docker + open source, no AWS) implements the same ports: see [`01-local-profile.md`](01-local-profile.md). ADR-0001–0003, 0005–0013 carry a local-profile scope note |
| Merge queue (ADR-0008) | Factory serial queue behind `Lander` is the first-run default in both profiles; native GitHub queue is an adapter for orgs on Enterprise Cloud |
| Factory UI / run page (ADR-0015) | Backstage dropped. One Factory Console for both profiles reads a `/v1` run read model on the Factory API: embedded pages in factoryd (v0), standalone web app (v1) (P10-D06) |
| Model access in `local` | Anthropic API or Ollama, chosen by `FACTORY_MODEL_PROVIDER`; no gateway (local-only exception to P08-D02) |

## Open platform questions

1. Can AgentCore Gateway route model calls to LiteLLM as a custom target, keeping one budget point? (ADR-0009, W0 spike)
2. Is Buildkite's SaaS control plane acceptable for build metadata, or do we need fully self-hosted CI later? (ADR-0011)
3. Temporal self-hosted vs. Temporal Cloud if ops load exceeds 3 FTE? (ADR-0007)
4. Which monorepo pilots `submitqueue`, and what speculation depth? (ADR-0008)
5. ~~Do we fork Backstage plugins or build a Factory UI from scratch after year one?~~ Resolved by ADR-0015: our own
   Factory Console web app, no Backstage. The read API stays shell-neutral, so a portal can still be added later.
6. How much open source in production: do AgentCore Runtime, AgentCore Gateway and Bedrock stay, or do agents run on
   EKS with LiteLLM and the Anthropic API? (ADR-0014 open question 1; reopens ADR-0006, ADR-0009, ADR-0013)
