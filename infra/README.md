# infra/

AWS landing zone for the factory: four factory accounts (`factory-control`, `factory-agents`,
`factory-build`, `factory-audit`) plus workload accounts per environment. See
[docs/blueprint/platform/00-build-stack.md](../docs/blueprint/platform/00-build-stack.md#account-and-cluster-topology).

**Open decision (ADR-0013, to write):** IaC tool. Candidates: Terraform/OpenTofu (multi-account,
org-wide modules, matches most platform teams) vs. AWS CDK in Go (same language as the control plane).
Nothing gets provisioned from this repo until that ADR is accepted.
