# Proof of work: PR #151 (closes #69)

- PR: #151 (P09: Authenticate self-hosted gate decisions and display the reviewed head)
- Issue: #69. Spec: docs/specs/69-decision-identity.md
- Reviewed SHA: 653d31b2f857f3f90c7156d39a566367d90c5561. Merge base: c7e0be04fea52763140abf4351cce8c353bae283 (current main, not behind)
- Date (UTC): 2026-12-20
- Toolchain: go1.27.5 darwin/arm64, Python 3.15.3 (agents venv via make setup-agents), Docker 29.10.2, node v26.10.0
- Logs are trimmed to the last 300 lines plus any FAIL/SKIP/panic lines. Raw logs stay local.
- Supersedes the earlier proof at 2f5990f (merge of #152 changed the redaction contract).

## Commands (clean detached worktree at the reviewed SHA)
| Command | Exit | Result | Duration |
|---|---|---|---|
| make lint | 0 | pass (go vet, no findings) | 1s |
| make test | 0 | pass: 20 Go packages ok, Python 151 passed, 0 skipped | 28s |
| make test-e2e | 0 | pass (real in-process Temporal) | 7s |
| make test-pg (rv-pg-151, port 55151, started and stopped by reviewer) | 0 | pass, 41 PASS lines, 0 FAIL/SKIP | 2s |
| make test-console | 0 | 73 tests, 73 pass, 0 fail, 0 skipped | 1s |

## Spec trace
| Scenario | Summary | Tests | Result |
|---|---|---|---|
| S69-1 | Authorized owner/reviewer decision returns 202, reviewer limited to A2 | internal/api/decision_test.go (spec: S69-1) | pass |
| S69-2 | Missing/ambiguous/mismatched/out-of-scope credentials return 403 and audit; 400/409/503 cases do not signal | internal/api/decision_test.go (spec: S69-2) | pass |
| S69-3 | gate.human-decided and run.decision record by, approve, head_sha, proof_ref; Console shows them | internal/playbook/risk_audit_test.go TestDecisionEvidence; console/test/details.test.mjs | pass |
| S69-4 | Credential-bearing reason is redacted; approvals drop text; GET and audit omit the secret | internal/playbook/risk_audit_test.go TestDecisionEvidence, TestDecisionSignalReason; internal/api/decision_test.go; reason_test.go (#152, exact terminal reason) | pass |
| S69-5 | Temporal gRPC and UI ports bind to IPv4 loopback | deploy/local/telemetry_test.go | pass |

### Redaction conflict resolution (scrutiny)
- workflow.go returns the constant `redactedReason` ("details redacted") as the whole terminal reason; no prefix, matching #152's contract (verified by #152's reason_test.go, which passes).
- Only the two redacted rows of TestDecisionEvidence changed from "rejected by owner: details redacted" to the bare "details redacted". The safe-prose row now asserts the full "rejected by owner: missing basic tests" (kept). All `NotContains(planted secret)` assertions on audit and GET are unchanged, as are the evidence, status, event-count and attribute assertions. No assertion removed or skipped; the secret-absence guarantees S69-3/S69-4 prove are intact. The substring check on the redacted rows is slightly looser than exact equality; exactness is covered by #152's reason_test.go.
- workflow.go change is a constant comparison and string return: no time, randomness, network or goroutines.

## CI on the reviewed SHA
agents pass (https://github.com/tmorais/software-factory/actions/runs/50645870229/job/156276209412), compose-demo pass (https://github.com/tmorais/software-factory/actions/runs/50645870229/job/156276209401), egress pass (https://github.com/tmorais/software-factory/actions/runs/50645870229/job/156276209430), go pass (https://github.com/tmorais/software-factory/actions/runs/50645870229/job/156276209141), images pass (https://github.com/tmorais/software-factory/actions/runs/50645870229/job/156276209437), work-item pass (https://github.com/tmorais/software-factory/actions/runs/50645870234/job/156276209398).

## Gates
| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base main, Closes #69, Spec line and project Spec field match, Pillar P09/ADR-0022/Step self-hosting set |
| 2 CI | pass | all six checks green on the SHA, mergeStateStatus CLEAN |
| 3 Scope | pass | diff limited to decision auth, evidence, console display, compose loopback, spec, tests |
| 4 Invariants | pass | no charter/policy change, workflow deterministic, tests not weakened (see scrutiny), no credentials (digests only) |
| 5 Decision hygiene | pass | no new technology; decision-log untouched |
| 6 Full suite | pass | lint, test, test-e2e, test-pg, test-console all exit 0 |
| 7 Spec match | pass | S69-1..S69-5 each have a passing test |
| 8 Hygiene | pass | no secrets in diff; commits cite P09/ADR |
