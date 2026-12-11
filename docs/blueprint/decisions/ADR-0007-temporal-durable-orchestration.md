# ADR-0007 — Temporal as the durable orchestration engine

| Field | Value |
|---|---|
| Status | Proposed |
| Door | One-way — every loop, playbook and campaign is written as Temporal workflows |
| Date | 2026-12-10 |
| Deciders | Dir. Factory Platform, Dir. SRE, Chief Architect |
| Pillars affected | P02, P03, P06, P07, P13, P15 |
| Supersedes | P03-D05 (Step Functions) |
| Revisit trigger | Temporal operations > 3 FTE; or workflow availability < 99.9% for a quarter (then evaluate Temporal Cloud) |

## Context
- Uber's platform lists durable long-running workflows, scheduled loops and self-improvement loops as capabilities.
  Cadence, the predecessor of Temporal, originated at Uber.
- Factory workflows are long (hours to days for campaigns), need retries with backoff, timers, human signals (approve,
  extend budget, kill), versioning while in flight, and fan-out to thousands of repos.
- Workflows are code our engineers will read, test and review; Go and Python SDKs match the stack.

## Decision

> **Amended by ADR-0014 (2026-12-11), `local` profile:** Temporal runs as the dev server in Compose (Postgres-backed when persistence matters) instead of EKS + Aurora. Workflow code and versioning are identical.

We will run **Temporal self-hosted on EKS** in `factory-control`, with **Aurora PostgreSQL** for persistence and
visibility, one namespace per environment, and workers per loop domain (inner/PR, review, landing, playbooks, campaigns,
self-improvement). Workflows are versioned with the Work Order schema.

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| Step Functions | Fully managed; IAM-native | JSON/ASL definitions; less natural for long code-heavy loops and in-flight versioning; AWS-only | Weaker fit for code-first loops and portability |
| **Temporal on EKS** | Code-first; signals, timers, versioning; Uber lineage; portable | We operate a stateful critical system | **Chosen** |
| Temporal Cloud | No ops | SaaS dependency outside AWS accounts | Kept as fallback (revisit trigger) |
| Argo Workflows | K8s-native DAGs | Weak for long-lived, signal-driven workflows | Better for batch than loops |

## Consequences
- **Positive:** One programming model for all loops; deterministic replay aids audit and debugging.
- **Negative:** On-call for Temporal; schema upgrades; history size limits require continue-as-new for campaigns.
- **Risk:** Temporal outage stalls the factory but not human delivery (humans can always land through GitHub).

## Fitness function
Workflow start latency p99 < 1 s; workflow availability ≥ 99.9%; Temporal ops ≤ 3 FTE.

## History
- 2026-12-11: Amended by ADR-0014 (local-first, AWS optional): scope note added under Decision.
