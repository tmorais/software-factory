# Recover red CI after update-branch

- Issue [#68](https://github.com/tmorais/software-factory/issues/68), row 5d of [#49](49-self-hosting.md)
- P06, P07, ADR-0025
- Verification with `make test` using fake ports and local Git

## Contract

Only a failed factory CI or required GitHub check verdict tied to the Lander's updated head can resume
the PR loop. Carry its failure names and output tail to the existing fixer.
Keep the same branch, PR, spend and attempt counter. Leave the PR open on
failure. Checks on an unchanged head retain their existing landing behavior. No cutover.

## Scenarios

### S68-1 Updated head fails verification

Given a reviewed A2 PR behind main, when factory CI fails after update-branch,
then release the landing slot without merging, audit the updated SHA, fix
that head and repeat CI, risk, policy and human approval before landing the
fixed SHA. A moved checkout or concurrent push must not be overwritten.

### S68-2 Recovery stays bounded

Given earlier fixes or spend, when landing encounters red CI, then enforce
the shared attempt limit, autonomy floor, kill switch and remaining budget.
Never land an exhausted or halted run.

### S68-3 Fail closed and replay

Given a mismatched verdict, missing details, another landing error or a
pre-change history, when landing fails, then fail without starting a fixer.
