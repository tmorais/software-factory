# PR #213 · A2 regression coverage · #197

Reviewed 910519493df64b2c29c134f2040d45c021ead21e against b2d3d117550750b193d379ad4721b379ca83890d on 2026-12-21 UTC. Go 1.27.5 darwin/arm64, Python 3.9.6 (system), Docker 29.10.2. P13 memory came from docs/diary/lessons.md. Proofs #146 and #58 support running database tests separately on an isolated port.

## Spec trace

Scenario | Given, when and expected result | Test and location | Result
---|---|---|---
S114-2 | Compile approved scenarios into ordered units and execute verification offline | TestCompileValidWorkOrder, TestUnitsFromScenarios, TestVerificationCommand in internal/wocompile/wocompile_test.go:62–97 and scripts/test-verify-image.sh:27 | Pass
S114-6 | A2 spends $5 then fails a $2 fix against a $6 cap. Halt at $7 with one charged attempt and no land | TestSelfFailedAutoFixBudget in internal/playbook/self_regression_test.go:19 | Pass
S114-7 | After rejection, deny replay and preserve the old status on supersession | TestRejectedDecisionReplayAndSupersession in internal/api/decision_test.go:153 and TestFactoryReviewReject in internal/playbook/factory_review_test.go:42 | Pass
S114-8 | Missing coverage in a green review produces denial | test_missing_scenario_denies_otherwise_green_review in agents/tests/test_factory_review.py:233 | Pass
S114-9 | Approval records the reviewer and digest, displays the decision and pins land to the approved head | TestSelfApprovalTimelineAndLand in internal/playbook/self_regression_test.go:43 | Pass
S114-11 | Reject verification overrides and deny forbidden changes before land | TestConfigRejectsVerificationOverride in cmd/wocompile/main_test.go:17 and TestSelfVerificationDenial in internal/playbook/self_regression_test.go:92 | Pass
S114-15 | Failed, halted and rejected orders give identical nonempty PR and Console reasons | TestSelfTerminalCommentAndConsole in internal/playbook/self_regression_test.go:129 | Pass
S114-18 | Reject unsafe proof and verify frozen bytes and project link after publication | test_unsafe_proof and test_publish_proof in agents/tests/test_factory_proof.py:85,199 and agents/tests/test_factory_review_routing.py:95 | Pass
S114-19 | Compile feature and refactor inputs with fake preflight and validate the pointer on disk | TestIntentPointerOnDisk in cmd/wocompile/main_test.go:113 | Pass

## Review gates

Gate | Result | Evidence
---|---|---
1 Tracking | Pass | Ordinary PR linked to #197, P13, ADR-0025, self-hosting and docs/specs/114-self-regression.md on project 2
2 CI | Pass | [Go, agents, images, egress and compose-demo](https://github.com/tmorais/software-factory/actions/runs/50844231310) and [work-item](https://github.com/tmorais/software-factory/actions/runs/50844236949)
3 Scope | Pass | Eight B2 rows changed. B1 rows preserved. S114-17 remains outside this diff and has tests in #212. Its baseline still says Missing.
4 Invariants | Pass | No runtime edits. Local doubles preserve assertions and exercise budget and approval boundaries.
5 Decisions | Pass | ADR-0025 regression tests introduce no new technology or policy.
6 Local | Pass | Detached checkout, disposable Postgres on 55213 and offline image. No inference or live factory run per ADR-0014 and review scope.
7 Spec | Pass | Tagged assertions cover the assigned cases and the additional A2 spend check above.
8 Hygiene | Pass | P13 and ADR-0025 cited. No credentials or binaries in the diff.

## Local evidence

Logs retain the last 300 lines plus any FAIL, SKIP or panic lines. Durations are approximate wall times from log timestamps. Go unit and e2e totals count packages. Database cases ran separately with no skips.

Command | Exit | Passed | Failed | Skips reported | Duration
---|---|---|---|---|---
make lint | 0 | 1 | 0 | 0 | 11s
make test | 0 | 21 Go packages and 197 Python tests | 0 | 0 | 41s
make test-e2e | 0 | 1 package | 0 | 0 | 13s
make test-pg | 0 | 112 | 0 | 0 | 3s
make test-verify-image | 0 | 2 green runs and 3 expected failures detected | 0 | 0 | 177s
