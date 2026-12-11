# ADR-0012 — Open-source delivery: Argo CD, Argo Rollouts, OpenFeature + flagd

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way |
| Date | 2026-12-10 |
| Deciders | Dir. SRE, Dir. Code Infrastructure, Security Engineering |
| Pillars affected | P07, P15, P09 |
| Revisit trigger | Kill-switch drill > 2 min to effect; or rollback rate of factory changes > 0.6% |

## Context
- Factory-landed changes must deploy only from verified main, through canaries with automated rollback on SLO burn (P07-D05).
- The autonomy charter needs per-class and global kill switches that every playbook step checks (P15-D04). The kill switch
  must work when the factory control plane is degraded.

## Decision

> **Amended by ADR-0014 (2026-12-11), `local` profile:** flagd reads flag files from `deploy/flags/` instead of syncing from S3. Argo CD/Rollouts are not part of `local` (the factory does not deploy locally); canary analysis on Prometheus instead of CloudWatch is the open-source path when it is added.

- **Argo CD** (pull-based GitOps) in each workload account syncs from GitOps repos; the factory never holds production deploy credentials.
- **Argo Rollouts** runs canaries with analysis templates on CloudWatch and Amazon Managed Prometheus metrics; automatic abort and rollback.
- **OpenFeature** SDKs in Temporal workers, Strands agents and the landing evaluator read **flagd**. Flag definitions are
  versioned files in a policy repo, published to S3; flagd instances sync from S3, so a kill flips even if Factory API or Temporal is down.
- Flag changes for charter levels require two-person review; the kill flag can be flipped by any SRE on-call via a break-glass path.

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| CodePipeline + CodeDeploy + AppConfig | Fully managed | Less GitOps-native on EKS; weaker portability | OSS strategy |
| Argo + AppConfig for flags | Managed flag store | Second paradigm for flags | Chose one OSS standard |
| **Argo CD + Rollouts + OpenFeature/flagd** | Portable, GitOps, vendor-neutral flag API | We operate flagd and Argo | **Chosen** |

## Consequences
- **Positive:** Deploy and flag logic portable; pull model reduces credential exposure.
- **Negative:** Argo CD at scale needs sharding; flagd HA design and drills.

## Fitness function
Kill switch effect < 2 min in drills; rollback rate ≤ 0.6%; land-to-deploy −18%.

## History
- 2026-12-11: Amended by ADR-0014 (local-first, AWS optional): scope note added under Decision.
