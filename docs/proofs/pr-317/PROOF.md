# Proof of work: PR #317 (closes #315)

| Field | Value |
|---|---|
| Reviewed head | `b9b9b09e8ca6b5e6379e40fd1eb4caf55c1a1c90` |
| Merge base | `41a72cc614470e1a8f16ed510ac6031388fc2b0e` |
| Date (UTC) | 2026-12-24 |
| Toolchain | go 1.27.5 darwin/arm64, host Python 3.15.3, agents venv Python 3.14.11, Docker 29.10.2 |
| Verdict | all gates pass |

This replaces the round-one proof for head `9277623f`, where gate 7 failed. Logs keep the last 300 lines plus every
`FAIL`, `SKIP` or `panic` line.

## Route (ADR-0025)
Ordinary PR. The local factory lists 17 Work Orders, all targeting `tmorais/factory-sandbox`; none targets this
repository. The PR closes only #315.

## Commands (run by the reviewer at the reviewed head)

| Command | Exit | Result | Log |
|---|---|---|---|
| `make setup-agents` | 0 | ready | |
| `make lint` | 0 | pass | lint.log |
| `make test GO_TEST_FLAGS=-count=1` | 0 | Go packages ok; Python 444 passed | unit.log |
| `go test -count=1 -json ./...` (to count) | 0 | 1137 pass, 0 fail, 48 skip (database cases) | skips.log |
| `make test-e2e` | 0 | pass | e2e.log |
| same, `-json` in `test/e2e` | 0 | 7 pass, 0 fail, 0 skip | skips.log |
| `make test-pg` (own container `rv-pg-317`, port 55317) | 0 | 141 pass, 0 fail, 0 skip | pg.log |
| `go test -count=1 -v ./deploy/local` | 0 | 9 pass, 0 fail, 0 skip | compose.log |
| `python3 docs/blueprint/scripts/build_decision_log.py` | 0 | no diff | |

All 48 unit-run skips are `pgstore`, `pgaudit` and `lander` database tests, and each name passed in `make test-pg`.

## Mutations (each applied alone, then restored; tree clean afterwards)

| Mutation | Result | What failed |
|---|---|---|
| M1 runner accepts `refused` as completed | caught | hybrid refused plan, implement, review; single-provider run and Auto-Fix |
| M2 `refused` accepted for hybrid roles only | caught | hybrid refused plan, implement, review |
| M3 empty-summary check removed | caught | the three hybrid rows without summary |
| M4 `hybrid.go` drops the refused stage's cost | caught | all six hybrid refused rows |
| M5 runner retries `refused` | caught | hybrid and single-provider refused tests |
| M6 runner drops the refused cost | caught | hybrid and single-provider refused tests |
| M7 handler reports a refusal as `completed` | caught | `test_refusal.py`, 3 failed |
| M8 handler drops the refused cost | caught | `test_refusal.py`, 3 failed |
| M9 Compose frontier default removed | caught | `deploy/local` `TestFrontierModel` |

M2, M3 and M4 repeat the round-one findings. Output: mutations.log.

## Spec trace (`docs/specs/315-models-per-role.md`)

| Scenario | Then | Tests | Result |
|---|---|---|---|
| S315-1 default model | `claude-sonnet-5-6`, 2/10 | `agents/tests/test_refusal.py` `test_anthropic_default_is_sonnet_5_6` | pass |
| S315-2 explicit model | that model is selected | `test_explicit_model_wins`; `deploy/local` `TestFrontierModelDefaultsToOpus` | pass |
| S315-3 refusal | `refused`, never `completed`, with cost | `test_refused_frontier_role`, `test_refused_single_provider_run` | pass |
| S315-4 refusal over budget | `budget-exceeded` | same two tests | pass |
| S315-5 factory stops | non-retryable, cost carried, nothing pushed; empty hybrid summary is `InvalidHybridResponse` | `internal/agenthttp` `hybrid_test.go` `TestHybrid`; `runner_test.go` `TestFailureClassification`, `TestFailedAttemptsCarryTheirSpend` | pass |
| S315-6 frontier default | `claude-opus-5-6` | `TestFrontierModelDefaultsToOpus` | pass |

A refused **hybrid** role during Auto-Fix has no test of its own. Not a gate failure: S315-5 does not name Auto-Fix,
`AutoFix` calls the same `execute` as the first run and returns `charged(err, …)` before `commitAndPush`, the hybrid
rows cover `execute`, and a refused single-provider Auto-Fix is tested.

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 base and link | pass | base `main`; closes only #315; Pillar P04, ADR-0014, Step set; Spec in body and project |
| 2 CI | pass | agents, compose-demo, egress, go, images, security, work-item; `agent-image` does not run on pull requests |
| 3 scope | pass | every file serves #315 |
| 4 invariants | pass | no change to charter, kill switch, budget, workflow or contract; one test fake gained `stop_reason`; no assertion weakened |
| 5 decision hygiene | pass | ADR-0014 and ADR-0021 updated; decision log generator leaves no diff |
| 6 suites | pass | table above |
| 7 spec match | pass | spec trace above |
| 8 hygiene | pass | secret pattern scan of the diff is empty; no binaries; commits cite P04 ADR-0014 |
| 9 security (ADR-0027) | pass | below |

## Security review (gate 9)
Dispatch `ctx_2ad22895fa2e`, Claude Sonnet 5.6, succeeded; not the reviewer or implementer. Verdict pass for this head
and merge base; findings introduced: critical 0, high 0, medium 0, low 0. The transcript shows the definition loaded
first, and the diff (983 lines) requested in three ranges covering all of it, with compacted reads retrieved without a
query. Orca clips stored outputs, so the full output itself is not visible there. No earlier dispatch on that terminal
and one task in the transcript. Workspace head and reflog do not show this head. Clean checkout: not verifiable.
The only other security verdict for this PR is a pass for `9277623f` (`ctx_d31f44ffead1`); no block.

## Guardrail files
`AGENTS.md` and `.claude/agents/implementer.md` change only the implementer model pin. Owner comment 8031651759 on #315
(2026-12-24) covers that pin and the Opus 5.6 default for plan and review with its price and 30-day retention. The diff
stays within it.

## Memory (P13)
`.proofs/memory/patterns.md` was outdated, so the source is `docs/diary/lessons.md`: "Database skips revisited"
(checked in `docs/proofs/pr-146/PROOF.md`). Skips were counted by name and matched to the database run.
The implementer disclosed that its second-round memory check came after its edits.

## Not run
No live Claude call and no Ollama run: nothing here shows how Opus 5.6 or Sonnet 5.6 behave with a real request.

## Follow-up
The golden-task runner (`agents/src/factory_agents/evals`) does not special-case a `refused` attempt (out of scope
in the spec).
