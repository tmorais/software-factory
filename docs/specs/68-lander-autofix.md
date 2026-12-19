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

### S68-4 Duplicate or delayed approval

After a landing repair, the human decision must include `head_sha` for the
current repaired revision. Ignore unbound or stale decisions, including
duplicates queued at the first gate and signals delivered after the next
gate opens. Keep the original gate deadline. A timeout rejects the run.
The first gate retains compatibility with existing clients.

### S68-5 Required checks are pending

When GitHub blocks a merge after update-branch, confirm a completed failure
on the updated commit with GitHub's CheckRun.isRequired for this PR. If
required verification is pending and optional docs failed, keep polling.
Missing, mismatched or unavailable evidence cannot authorize Auto-Fix.
If the merge remains blocked, time out without writing a fix.

The container adapter must apply this rule before returning the updated
head verdict to Lander. After local success, a green required check and a
failed optional check allow a merge attempt. Pending checks that time out
or an unavailable required-check lookup stop landing without a repair.
If both required and optional checks fail, pass only the confirmed required
failure to Auto-Fix. A failed local verification can authorize a repair on
its own. Ordinary pre-landing CI retains its existing aggregation behavior.
