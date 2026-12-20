# Proof of work: PR #166 (closes #157)

Reviewed SHA 13d41fbeee1fdfa6e981d6fbc4dfee35c84da6f0, merge base 128d504 (main, unchanged, CI green), 2026-12-20 UTC.
Toolchain: go1.27.5 darwin/arm64, Python 3.15.3, Docker 29.10.2. Logs trimmed to their last 300 lines (all were shorter, so untrimmed).

## Commands
| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass (go vet) |
| make test | 0 | pass, Go ok, pytest 161 passed, 0 skipped |
| make test-e2e | 0 | pass |
| make test-pg (rv-pg-166, port 55166) | 0 | pass: pgstore, pgaudit, lander ok; 89 PASS lines, no SKIP/FAIL |
| go test -count=1 -v ./internal/api | 0 | ok, no SKIP/FAIL |

## Spec trace (docs/specs/157-self-request.md, parent 109)
| Scenario | Test | File | Result |
|---|---|---|---|
| S157-1 / S109-1 / S49-4 | TestSelfAdmissionClass | internal/api/self_profile_test.go | pass |
| S157-2 / S109-2 | TestSelfAdmissionPolicy | internal/api/self_profile_test.go | pass |
| S157-3 / S109-3 / S49-12 | TestCreateAdapterAdmission, TestWorkerAdmission | internal/api/api_test.go, worker_admission_test.go | pass |

## Findings
- Spec line 37 (S157-3 Test level) now says TestCreateAdapterAdmission is in internal/api/self_profile_test.go. It is in internal/api/api_test.go. The spec path fix introduced a new wrong path.
- pgstore body() change only swaps the fixture (in-profile bugfix at A2, make verify, full forbidden union, $8 cap). No assertion in self_admission_test.go changed; TestSelfAdmissionRace, TestSelfRefusalFreesSlot and TestSelfRetryRefusalKeepsSlot pass.
- This is the fourth review round (three earlier changes-requested), so the third-round escalation rule applies.

## Gates
| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass (project fields not re-queried in this proof) | base main, Closes #157, Spec line present |
| 2 CI | pending at time of writing | images, agents, work-item pass; go, egress, compose-demo pending |
| 3 Scope | pass | 7 files, all within issue |
| 4 Invariants | pass | no charter, workflow, killswitch, contract changes |
| 5 Decision hygiene | pass | no new tech, decision-log untouched |
| 6 Local suite | pass | table above |
| 7 Spec match | fail (minor) | S157-3 test path wrong, see findings |
| 8 Hygiene | pass | no secrets |
