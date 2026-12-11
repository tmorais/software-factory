# ADR-0011 — Buildkite agents on EKS, Bazel remote cache and execution for monorepos

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way |
| Date | 2026-12-10 |
| Deciders | Dir. Code Validation & CI, Dir. Code Infrastructure, FinOps |
| Pillars affected | P06, P07, P12 |
| Revisit trigger | CI queue p90 > 10 min at peak; or build metadata residency requirement rules out a SaaS control plane |

## Context
- Uber reports CI load at 2× the jobs of a year earlier; the inner loop cut CI runs per PR by ~20%.
- Mixed repo topology: monorepos need remote caching and execution; service repos need cheap elastic runners.
- Buildkite keeps orchestration in its SaaS control plane while agents and code stay in our accounts.

## Decision

> **Amended by ADR-0014 (2026-12-11), `local` profile:** the CI port runs the Work Order's `verification_command` in a container against the agent's commit, and reads GitHub Actions statuses where a repo has them. Buildkite and Bazel remote execution are `aws` only.

Run **Buildkite agents on EKS** in `factory-build` (Karpenter, spot for agent-originated jobs, on-demand for human hotfix
queues), with **priority queues** matching P07 traffic rules. Monorepos use **Bazel remote cache and remote execution**
(bazel-remote or Buildbarn on EKS, S3-backed). The same devpod images run in the inner loop and CI.

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| CodeBuild + Bazel cache | Fully managed AWS runners | Less control over queues and priority; per-minute cost at 2× volume | Queue control matters at agent pace |
| GitHub Actions runners on EKS (ARC) | One surface with GitHub | Weaker large-monorepo pipeline ergonomics | Monorepo needs |
| **Buildkite on EKS** | Strong monorepo pipelines, dynamic pipelines, priority queues; code stays in our accounts | SaaS control plane (not AWS, not OSS) | **Chosen** |

## Consequences
- **Positive:** Elastic, prioritized CI; agent jobs on spot cut cost.
- **Negative:** Vendor contract; build metadata leaves AWS accounts.

## Fitness function
CI queue p90 ≤ 10 min; CI cost per landed change −20%; cache hit rate ≥ 80% on monorepos.

## History
- 2026-12-11: Amended by ADR-0014 (local-first, AWS optional): scope note added under Decision.
