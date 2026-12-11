# ADR-0006 — Hybrid substrate by plane

| Field | Value |
|---|---|
| Status | Proposed |
| Door | One-way (Council approval) — sets operating model, skills and cost structure for every plane |
| Date | 2026-12-10 |
| Deciders | VP Engineering, Dir. Factory Platform, Dir. SRE, Security Engineering |
| Pillars affected | P03, P08, P10, P12 |
| Revisit trigger | EKS platform ops > 15% of Factory Platform capacity for 2 quarters; or AgentCore lacks a capability needed by a chartered class |

## Context
- The platform needs both managed agent isolation (microVM sessions, workload identity, tool gateway) and open-source
  services that run best on Kubernetes (Temporal, Argo CD/Rollouts, Backstage, LiteLLM, Buildkite agents, Bazel cache, Zoekt).
- AgentCore provides Runtime (microVMs), Runtime Instances (EC2 in our accounts, nested virtualization), Gateway, Identity,
  Memory, Policy, Observability and Agent Registry as managed services.
- Running agents on EKS ourselves means building sandboxing (Firecracker/Kata), session scaling and identity — undifferentiated work.

## Decision

> **Amended by ADR-0014 (2026-12-11), `local` profile:** agents run in plain Docker containers and control services in Docker Compose; no EKS or AgentCore. Plain Docker is not a security boundary for hostile code: local runs trusted repos only until a stronger isolation option (gVisor, Kata, microVM) is added. The `aws` production design below is unchanged.

We will run the **agent plane on AgentCore** and the **control, build, delivery and knowledge services on EKS** (Karpenter,
multi-AZ), with data on AWS managed stores (Aurora, DynamoDB, Neptune, S3). Each plane lives in its own account (see
`platform/00-build-stack.md`).

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| EKS-centric | Maximum portability; one substrate | We build agent sandboxing, identity, session scaling | Undifferentiated, high security risk |
| Serverless-first | Least ops | OSS choices (Temporal, Argo, Backstage) do not fit; less portable | Conflicts with OSS strategy |
| **Hybrid by plane** | Managed where risk is highest; OSS where portability matters | Two operating models; EKS platform team required | **Chosen** |

## Consequences
- **Positive:** Agent isolation and identity are managed; OSS services stay portable.
- **Negative:** A platform-ops capability for EKS (upgrades, Karpenter, add-ons) must be staffed (≈4–6 engineers).
- **Risk:** Cross-plane latency and IAM complexity → VPC endpoints, one IAM boundary per account, shared OTel trace context.

## Fitness function
EKS platform toil ≤ 15% of Factory Platform capacity; agent session cold start p90 < 30 s.

## History
- 2026-12-11: Amended by ADR-0014 (local-first, AWS optional): scope note added under Decision.
- 2026-12-11: ADR-0015 drops Backstage; the Factory UI is the Factory Console web app on EKS. Context above keeps the original list.
