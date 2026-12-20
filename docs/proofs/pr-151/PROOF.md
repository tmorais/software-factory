# Proof of work: PR #151 (issue #69)

- PR: #151 P09: Authenticate self-hosted gate decisions and display the reviewed head
- Issue: #69 (spec: docs/specs/69-decision-identity.md)
- Reviewed SHA: 2f5990fc9c18ee9776326bd44d6ec59df260e15e (PR head 21df01a merged with main 43ef131 via `gh pr update-branch`; merge base 43ef131)
- Date (UTC): 2026-12-20
- Toolchain: go1.27.5 darwin/arm64, Python 3.15.3 (agents venv), Docker 29.10.2
- Verdict: **NOT MERGEABLE: go tests fail on the reviewed SHA (new defect from the merge with #152)**
- Logs trimmed: each `.log` here holds FAIL/SKIP/panic lines plus the last 300 lines of the full local log.

## Commands

| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test | 2 | FAIL: Go package internal/playbook, 6 failing test entries (3 subtests plus 2 parents plus TestTerminalReport/rejected); Python 133 passed (run separately, exit 0) |
| make test-e2e | 0 | pass |
| make test-pg (rv-pg-151, isolated PostgreSQL) | 0 | pass |
| make test-console | 0 | pass |

Failing tests: TestTerminalReport/rejected (report_test.go:62), TestTerminalReasonAcrossOutputs/{unicode_bearer,database_URI,authorization} (report_test.go:129). Expected `details redacted`, got `rejected by reviewer: details redacted`. Cause: PR's `HumanDecision.ForSignal()` redacts a credential-bearing rejection reason before the workflow builds `"rejected by "+By+": "+Reason`, so main's terminal `publicReason` filter (#152) no longer collapses the whole string. These tests pass on main (CI run 50639558249) and fail on this SHA. Not fixed by changing tests: either the PR must preserve #152's terminal output contract, or the owner must decide to change that contract.

## Spec trace (docs/specs/69-decision-identity.md)

| Scenario | Summary | Test | Location | Result |
|---|---|---|---|---|
| S69-1 | Authorized owner or reviewer decision returns 202 | TestSelfDecision | internal/api/decision_test.go:33 | pass |
| S69-2 | Denied (403/400/409/503), audited, zero signals | TestSelfDecision | internal/api/decision_test.go:33 | pass |
| S69-3 | gate.human-decided and run.decision carry by, approve, head_sha, proof_ref; Console shows them | TestDecisionEvidence; console details test | internal/playbook/risk_audit_test.go:53; console/test/details.test.mjs:70 | pass |
| S69-4 | Credential text kept out of GET, audit and signal | TestDecisionEvidence, TestDecisionSignalReason, TestSelfDecision | risk_audit_test.go:53,121; decision_test.go:33 | pass (but interacts with failing #152 tests above) |
| S69-5 | Temporal ports bind to IPv4 loopback | TestTelemetryTopology | deploy/local/telemetry_test.go:25 | pass |

## CI on the reviewed SHA

| Check | Result | Run |
|---|---|---|
| go | FAIL | https://github.com/tmorais/software-factory/actions/runs/50640879224/job/156260581422 |
| agents | pass | https://github.com/tmorais/software-factory/actions/runs/50640879224/job/156260581456 |
| compose-demo | pass | https://github.com/tmorais/software-factory/actions/runs/50640879224/job/156260581574 |
| egress | pass | https://github.com/tmorais/software-factory/actions/runs/50640879224/job/156260581607 |
| images | pass | https://github.com/tmorais/software-factory/actions/runs/50640879224/job/156260581477 |
| work-item | pass | https://github.com/tmorais/software-factory/actions/runs/50640879221/job/156260581044 |

## Gates

| # | Gate | Result | Evidence |
|---|---|---|---|
| 1 | Base and link | pass | base main, Closes #69, Spec line present |
| 2 | CI | FAIL | go check failed on the reviewed SHA |
| 3 | Scope | pass | 15 files, all within issue #69 |
| 4 | Invariants | pass | workflow.go change deterministic (regexp/base64 only); no ceilings, kill switch or budget touched; no credentials in diff |
| 5 | Decision hygiene | pass | no new technology; decision-log untouched |
| 6 | Full local suite | FAIL | make test exit 2 (internal/playbook) |
| 7 | Spec match | pass for coverage | every S69-1..5 has a referencing, passing test |
| 8 | Hygiene | pass | no secrets or binaries |

## Review history and owner status

Earlier findings (round 1: evidence-only retention, unaudited store conflict; round 2: standalone Basic credentials) were fixed in 8cba06a..21df01a and none remain open, so no follow-up issues were needed. The owner waived a third round per the coordinator. The only blocker is the new failure above.
