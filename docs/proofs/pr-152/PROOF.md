# Terminal PR reasons · PR #152 · issue #67

Independent second review on 2026-12-19 UTC. Reviewed `38f9d34523b8fe5c343ccd79b67fd4dded792d2e` against merge base `14cb99bf3387c26b0b1bf6630eff841a6d12125f`. Go 1.27.5 darwin/arm64, system Python 3.9.6, test Python 3.14.8, Docker 29.10.2.

## Verification

| Command or probe | Exit | Passed | Failed | Skipped | Wall time |
|---|---:|---|---:|---:|---:|
| `make lint` | 0 | 1 vet command | 0 | 0 | 3s |
| `make test` | 0 | 20 Go packages and 133 Python tests | 0 | See JSON rerun | 39s |
| `go test -json ./...` | 0 | 211 top-level tests | 0 | 10 | 22s |
| `pytest -q --junitxml=…` | 0 | 133 | 0 | 0 | 16s |
| `make test-e2e` | 0 | 1 package | 0 | 0 | 12s |
| `make test-pg` | 0 | 31 | 0 | 0 | 5s |
| `go test -count=1 -race ./internal/playbook ./internal/forge ./internal/agenthttp` | 0 | 3 packages | 0 | 0 | 20s |
| `go test -count=1 -v (terminal and reason tests)` | 0 | 4 | 0 | 0 | 2s |
| `TestCaptureFailure with base workflow` | 0 | 1 history | 0 | 0 | 16s |
| `TestReplayFailure with revised workflow` | 0 | 1 history | 0 | 0 | 24s |
| `TestStartRefusesBusyConsolePort (isolated Docker)` | 0 | 1 | 0 | 0 | 10s |

Package counts use the Make output. The JSON rerun counts Go top-level tests separately. Nine top-level database skips in the normal unit run were covered by isolated PostgreSQL 17. TestStartRefusesBusyConsolePort skipped because local port 18088 was in use. The first isolated image lacked the Docker CLI, so the test stopped before checking the port. After adding the CLI the isolated rerun passed with Go 1.26.12 on Linux arm64, leaving the existing listener alone. Logs retain the last 300 lines and any FAIL, SKIP or panic lines. Raw output stays local.

Claude Code invoked fixed scripts through local Ollama. All five runs reported only `qwen3.8:27b` and zero permission denials. Tests used deterministic fakes and a loopback HTTP server. No live delivery, inference inside tests, AWS, self-target run or cutover.

## Scenario trace

| Scenario | Given, when and expected result | Test | Source | Result |
|---|---|---|---|---|
| S67-1 | A terminal PR reports a failure, halt or rejection. Exhausted retries preserve the outcome. Success and shadow completion skip reporting. | TestTerminalReport | internal/playbook/report_test.go:36 | Pass |
| S67-2 | Nested errors retain the outer label. Normalized credentials are redacted before length limits. Safe reasons survive. | TestPublicReason | internal/playbook/reason_test.go:11 | Pass |
| S67-2 | Synthetic failures and rejections yield identical safe reasons in the Console query, terminal audit and fake GitHub comment. | TestTerminalReasonAcrossOutputs | internal/playbook/report_test.go:91 | Pass |
| S67-3 | An ambiguous POST reconciles on page two. A closed PR gets no comment. | TestTerminalCommentRetry | internal/agenthttp/report_test.go:16 | Pass |

A temporary Go overlay substituted the previous reason filter from `08fbb9a` into the new regression cases. It reproduced the nested diagnostic and Unicode Bearer and database URI disclosures. The revised filter returned only the landing failure label or a redaction message. My first temporary replay probe did not compile because of a local variable name collision. After correcting the probe, a temporary overlay captured a failed PR history with the pre-change workflow on in-process Temporal. The revised workflow replayed it successfully.

GitHub offers no atomic comment creation keyed by run. Concurrent deliveries or delayed visibility can still duplicate a comment. Credential screening cannot detect arbitrary unlabeled secrets.

## Reviewed CI

All six passed. [agents](https://github.com/tmorais/software-factory/actions/runs/50467349746/job/155720379526), [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50467349746/job/155720379455), [egress](https://github.com/tmorais/software-factory/actions/runs/50467349746/job/155720379496), [go](https://github.com/tmorais/software-factory/actions/runs/50467349746/job/155720379241), [images](https://github.com/tmorais/software-factory/actions/runs/50467349746/job/155720379608), [work-item](https://github.com/tmorais/software-factory/actions/runs/50467349713/job/155720378865).

## Review gates

| Gate | Result | Evidence |
|---|---|---|
| 1. Base and link | Pass | Main, #67 only, project metadata and docs/specs/67-terminal-pr-reasons.md agree. |
| 2. CI | Pass | Six checks above on the reviewed head. |
| 3. Scope | Pass | Terminal reporting, adapter, spec and tests only. |
| 4. Invariants | Pass | Versioned delivery after terminal audit. Existing budget, kill and landing checks remain intact. |
| 5. Decisions | Pass | P07, ADR-0014, ADR-0024 and ADR-0025 reviewed. Decision log regeneration clean. |
| 6. Independent suites | Pass | All required commands and uncached race checks passed. |
| 7. Spec | Pass | Three scenarios traced above. |
| 8. Hygiene | Pass | P07 in both commits. Synthetic fixtures only. No binaries or credentials. |
