# Proof of work: PR #170 (closes #159)

- PR: #170 `tmorais/m1-sh-159`, issue #159, spec `docs/specs/159-self-runtime.md` (parent S109-4)
- Reviewed SHA: d13894ea8f35241218ecedaa301e60223809efe4; merge base ab24f76 (main, not behind)
- Date (UTC): 2026-12-20; Go 1.27.5 darwin/arm64, Python 3.15.3 (agents venv), Docker 29.10.2
- Memory check: read the project memory brief; lessons applied: dedicated Postgres port (`reviewer-pg.sh`, 55170), separate Go JSON run, Docker run for the busy-port test.
- Logs are trimmed: failures/skips/panics plus the last 300 lines. Full raw logs stay local.

## Commands
| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass (go vet, ruff, tsc) |
| make test | 0 | Go ok, Python 161 passed, 0 failed |
| go test -count=1 -json ./... | 0 | 623 pass, 0 fail, 43 skip (Postgres tests without PG_DSN, plus busy-port test) |
| make test-e2e | 0 | ok (in-process Temporal) |
| make test-pg (isolated Postgres 127.0.0.1:55170) | 0 | 89 PASS lines, 0 fail, 0 skip |
| make test-console | 0 | 73 pass, 0 fail, 0 skipped |
| TestStartRefusesBusyConsolePort in golang:1.26.12-bookworm | 0 | 1 passed, 0 skipped (host port 18088 belongs to a running demo; not touched) |

## Findings of the previous review (135e9c2), re-probed on d13894e
| Finding | Probe | Result |
|---|---|---|
| Stale startup verdict | `Server.SelfModel` runs on every self create after the mode check and before the worker check and any store row; nil or error gives 409, no row, no start. Test `TestSelfAdmissionRechecksCurrentModel`; `TestSelfModelCheckUsesCurrentEvidence` flips the agent to another model, kills it, and uses a non-http mode: all refused | fixed |
| Omitted port resolves to 80 | `Evidence.Check` for `http://localhost` and `:80` returns an error; only `:11434` passes (also `[::1]`, `host.docker.internal`) | fixed |
| Evidence exposed URL paths | Python `evidence()` of `http://localhost:11434/secret` or `?k=v` publishes empty; userinfo is dropped; Go rejects path, query, fragment, userinfo and https | fixed |
| Split mode fail closed | API process builds `SelfModel` from its own `-agent` and `-agent-url`; non-http or unreachable agent returns an error, so 409 | holds |

## Spec trace (S159-1, parent S109-4)
| Scenario | Summary | Tests | Result |
|---|---|---|---|
| S159-1 | Only the local profile serves self work: App auth, OTLP, pinned Ollama model, fresh evidence at admission and execution; no secrets, no fallback; ordinary queues unaffected | cmd/factoryd/self_profile_test.go:32 TestSelfProfile, :96 TestSelfModelCheckUsesCurrentEvidence; internal/api/api_test.go TestCreateAdapterAdmission, :173 TestSelfAdmissionRechecksCurrentModel; internal/api/worker_admission_test.go; internal/selfruntime/selfruntime_test.go:31; internal/agenthttp/self_runtime_test.go:21 TestSelfTargetReverifiesAgentModelAtExecution; deploy/local/self_profile_test.go:53,80,97; agents/tests/test_self_profile.py (6 tests) | pass |
| S109-4 | Same, parent scenario | same tests | pass |

No assertion was removed or loosened: fixtures gained the new evidence fields and the fixture agent answers `/ping`.

## CI on d13894e
images pass, agents pass, compose-demo pass, egress pass, work-item pass, go: see merge comment (run https://github.com/tmorais/software-factory/actions/runs/50648830988).

## Gates
| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base main, Closes #159, project item has Pillar P13, ADR-0025, step self-hosting, Spec field set; Spec line in body; no docs/proofs change |
| 2 CI | see merge comment | required checks on the final head |
| 3 Scope | pass | 21 files, all about #159 |
| 4 Invariants | pass | workflow.go untouched; kill switch and budget untouched; no credentials (placeholders only, owner approved key read and env example); charter untouched |
| 5 Decision hygiene | pass | no new technology; decision-log untouched |
| 6 Full suite by reviewer | pass | table above |
| 7 Spec match | pass | trace above |
| 8 Hygiene | pass | no secrets, no binaries, commits cite P13 / ADR-0025 |
