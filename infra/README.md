# infra/

AWS landing zone for the factory: four factory accounts (`factory-control`, `factory-agents`,
`factory-build`, `factory-audit`) plus workload accounts per environment. See
[docs/blueprint/platform/00-build-stack.md](../docs/blueprint/platform/00-build-stack.md#account-and-cluster-topology).

**Open decision ([ADR-0013](../docs/blueprint/decisions/ADR-0013-iac-tool.md), Proposed):** IaC tool.
The draft recommends AWS CDK in Go, with Terraform/OpenTofu as the strongest alternative.
Nothing gets provisioned from this repo until that ADR is accepted. This directory is the `aws` profile only;
the `local` profile needs no IaC (`deploy/local/`, ADR-0014).
