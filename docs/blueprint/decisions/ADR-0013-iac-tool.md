# ADR-0013 — Infrastructure as code tool for the factory landing zone

| Field | Value |
|---|---|
| Status | Proposed |
| Door | One-way (Council approval) — every account, cluster and AgentCore resource is written in it; switching later means rewriting and re-importing all state |
| Date | 2026-12-11 |
| Deciders | Dir. Factory Platform, Dir. SRE, Security Engineering |
| Pillars affected | P01, P03, P04, P08, P09, P12 |
| Revisit trigger | An AgentCore capability needed by a chartered class is not expressible in the chosen tool within 30 days of GA; or IaC change lead time p90 > 1 day for 2 consecutive months |

## Context
- The factory needs four factory accounts (`factory-control`, `factory-agents`, `factory-build`, `factory-audit`) plus
  one workload account per environment, each with its own IAM boundary (ADR-0006, `platform/00-build-stack.md`).
- Org guardrails are SCPs and resource control policies per OU (P08, P01). Something has to own them as code.
- The first W0 slice provisions `factory-control`: VPC, EKS (Karpenter), Aurora and Temporal (ADR-0007).
  Nothing gets provisioned from this repo until this ADR is accepted (`infra/README.md`).
- Application delivery to clusters is already decided: Argo CD pulls from GitOps repos (ADR-0012). This ADR covers
  only AWS resources: accounts, networks, clusters, managed stores, AgentCore and policy.
- The blueprint already names CDK in two places: P04 pushes gateway routing "via IaC (CDK `aws-bedrockagentcore`
  constructs)", and P09 deploys Cedar policy "via CDK". If we pick something other than CDK, those lines change.
- The control plane is Go (`internal/`, `cmd/factoryd`). The agents are Python (`agents/`).
- AgentCore coverage, as checked on 2026-12-11 from public sources:
  - **Terraform AWS provider:** has an `aws_bedrockagentcore_*` family, around 21 resources including
    `agent_runtime`, `agent_runtime_endpoint`, gateway, memory and identity. Some arguments still arrive late:
    `platform_version` was added through an issue (hashicorp/terraform-provider-aws#50244). Known bug: a failed
    runtime create can leave state that blocks the next apply (#45620).
  - **AWS CDK:** L1 `Cfn*` and L2 constructs are both in stable `aws-cdk-lib/aws-bedrockagentcore`. Runtime, Gateway
    (with targets and authorizers), Memory, Identity, Evaluation, Tools and Policy (`PolicyEngine`, `Policy`) all
    moved there from `@aws-cdk/aws-bedrock-agentcore-alpha`, which is now deprecated.
  - Sources: [terraform-provider-aws#50244](https://github.com/hashicorp/terraform-provider-aws/issues/50244),
    [terraform-provider-aws#45620](https://github.com/hashicorp/terraform-provider-aws/issues/45620),
    [Terraform AgentCore resource index](https://awsfundamentals.com/terraform/bedrockagentcore),
    [CDK AgentCore alpha README (deprecation and migration)](https://github.com/aws/aws-cdk/blob/main/packages/@aws-cdk/aws-bedrock-agentcore-alpha/README.md).
- CDK in any language, Go included, runs its code through jsii on a Node.js runtime. So CI and devpods need Node next
  to Go.

## Decision

> **Amended by ADR-0014 (2026-12-11), `local` profile:** scope is the `aws` profile only. The `local` profile needs no IaC (Docker Compose only). If production drops AgentCore (ADR-0014 open question 1), the first-party AgentCore constructs argument for CDK no longer holds and this ADR must be reopened.

**Recommended, pending Council:** We will write factory AWS infrastructure in **AWS CDK (Go)**, deployed by
CloudFormation, with one CDK app per account under `infra/`. Org-level SCPs and RCPs go in a separate stack in the
management account.

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| **AWS CDK (Go)** | Same language as the control plane; matches existing P04 and P09 text; first-party AgentCore constructs, L1 and L2, in stable `aws-cdk-lib`; CloudFormation handles rollback, and StackSets cover org-wide stacks | Needs Node.js (jsii) in CI and devpods; CloudFormation limits (500 resources per stack) and slow, opaque failures; most platform teams hire for Terraform, not CDK | **Recommended** |
| Terraform / OpenTofu | Industry default for multi-account landing zones; mature org and account-vending modules; explicit plan/diff; broad AgentCore resource family; OpenTofu avoids BSL licensing | New language (HCL) next to Go and Python; we must run remote state and locking (S3 + DynamoDB); P04 and P09 text must change; AgentCore arguments sometimes lag the API | Not recommended: the extra language and edits to blueprint text outweigh the module ecosystem, given AgentCore is first-party in CDK. **Strongest alternative.** Pick it if the platform team's existing landing zone is already Terraform. |
| Crossplane / ACK (in-cluster) | GitOps-native, same Argo CD flow as apps (ADR-0012) | Cannot bootstrap the cluster it runs in; AgentCore and Organizations coverage not verified | Could later handle per-tenant resources; cannot be the foundation |
| CloudFormation YAML directly | No extra toolchain | Verbose, no abstraction, no tests in Go | CDK gives the same engine with code reuse |

## Consequences
- **Positive:** One language (Go) for the control plane and its infra; AgentCore resources ship from AWS without
  waiting on a third-party provider; P04 and P09 stand unchanged.
- **Negative / costs:** Node.js in CI images and devpods; the platform team learns CDK; long CloudFormation deploys for
  large stacks. An organization that already has a Terraform landing zone ends up with two tools.
- **Risks and mitigations:**
  - New AgentCore features reaching L2 late → pin the `aws-cdk-lib` version; fall back to L1 `Cfn*` (or escape
    hatches) until the L2 catches up.
  - Stack size limits → one stack per plane resource group (network, cluster, data, AgentCore), with cross-stack
    references through SSM parameters.
  - Drift from changes made outside IaC → nightly CloudFormation drift detection, which alerts the owning team; an SCP
    denies write actions in factory accounts to every principal except the CloudFormation execution role and the
    break-glass role.
  - Existing org landing zone is Terraform → this ADR owns factory accounts only; the management-account SCP stack
    moves to the org's tool if one exists (see open question 1).

## Fitness function
- 100% of factory-account resources are declared in `infra/` (drift detection reports zero unmanaged resources).
- `cdk synth` plus unit tests (Go `assertions`) run in CI on every PR that touches `infra/`, p90 < 5 min.
- A new workload account goes from PR to ready baseline in ≤ 1 day.

## Kill criterion (if Experimental)
Not applicable while Proposed. If moved to Experimental: the decision ends if `factory-control`
(VPC, EKS, Aurora, Temporal) cannot be stood up and torn down cleanly from CI within W0.

## Open questions
1. Does the organization already run a landing zone (Control Tower, AFT, Terraform account vending)? If so,
   account vending and SCPs probably stay there, and this ADR narrows to resources inside factory accounts.
2. Do the stable `aws-bedrockagentcore` constructs cover Runtime Instances (P03) and the Cedar policy shape P09 needs?
   Verify with a `cdk synth` spike before acceptance.
3. Is Node.js acceptable in the hardened devpod image (P03, P08)?

## History
- 2026-12-11: Drafted (Proposed). Was the open decision in `infra/README.md`.
- 2026-12-11: Amended by ADR-0014 (local-first, AWS optional): scope note added under Decision.
