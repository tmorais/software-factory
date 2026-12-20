# Proof of work: PR #166 (closes #157)

Reviewed SHA 2eacd3e337c0cd909a0a590f3db49f719c3f669a, merge base db6d61e (origin/main, unchanged), 2026-12-20 UTC.
Toolchain: go1.27.5 darwin/arm64, Python 3.15.3, Docker 29.10.2. Logs trimmed to the last 300 lines plus FAIL/SKIP/panic lines (all were shorter, so untrimmed).

## Commands
| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass (go vet) |
| make test | 0 | pass: Go ok, pytest 161 passed |
| go test -count=1 -json ./... | 0 | 781 pass, 43 skip (all are Postgres-gated tests that make test-pg runs; none in internal/api) |
| make test-e2e | 0 | pass |
| make test-pg (rv-pg-166, port 55166) | 0 | pass: pgstore, pgaudit, lander ok; 106 PASS lines, no SKIP/FAIL |
| go test -v -run 'TestSelfAdmissionClass\|TestSelfAdmissionPolicy\|TestCreateAdapterAdmission\|TestWorkerAdmission' ./internal/api | 0 | 4 PASS, 0 SKIP |

## Spec trace (docs/specs/157-self-request.md, parent 109)
| Scenario | Test | File | Result |
|---|---|---|---|
| S157-1 / S109-1 / S49-4 | TestSelfAdmissionClass | internal/api/self_profile_test.go:72 | pass |
| S157-2 / S109-2 | TestSelfAdmissionPolicy | internal/api/self_profile_test.go:113 | pass |
| S157-3 / S109-3 / S49-12 | TestCreateAdapterAdmission, TestWorkerAdmission | internal/api/api_test.go:126, internal/api/worker_admission_test.go:85 | pass |

Spec line 37 now names internal/api/api_test.go for TestCreateAdapterAdmission, matching the code. pgstore self_admission_test.go only swaps its fixture to an in-profile self order; its assertions are unchanged and pass in make test-pg.

## CI on 2eacd3e
agents, compose-demo, egress, go, images, work-item: all pass (https://github.com/tmorais/software-factory/actions/runs/50652762137, work-item run 50652762128).

## Gates
| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base main, Closes #157, Spec line, project item has P13, ADR-0025, step self-hosting, spec path |
| 2 CI | pass | six of six checks green on the head |
| 3 Scope | pass | 7 non-proof files, all within the issue |
| 4 Invariants | pass | no charter, workflow, kill switch, contract, guardrail or credential change; tests not weakened |
| 5 Decision hygiene | pass | no new tech, decision-log untouched |
| 6 Local suite | pass | table above |
| 7 Spec match | pass | S157-1..3 each have passing tagged tests; spec paths correct |
| 8 Hygiene | pass | no secrets; commits cite P13 ADR-0025 |
| Round count | pass | owner decision (2026-12-20) approved merge without a further round |
