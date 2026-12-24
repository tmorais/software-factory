# Proof of work: PR #317 (issue #315): changes requested

- **Verdict:** changes requested. Gate 7 fails; not merged.
- **Reviewed head:** `9277623f12f25fc2ad769f53bec2ee4ec1f213fc`. **Merge base:** `41a72cc614470e1a8f16ed510ac6031388fc2b0e` (`main` at review time).
- **Date (UTC):** 2026-12-24. go1.27.5 darwin/arm64, Python 3.15.3 (system), Docker 29.10.2, strands-agents 1.71.0 in `agents/.venv`.
- **Route (ADR-0025):** ordinary. Factory API list returned 17 Work Orders, all targeting `tmorais/factory-sandbox`; PR closes only #315.
- **P13 memory:** the brief was outdated (its source commit differs from `main` under `docs/proofs` or `docs/diary`), so `docs/diary/lessons.md` from `origin/main` was used. Lesson: a passing unit run can omit database cases; capture the `make test-pg` exit separately.

## Findings (gate 7)

The code on this head behaves as the spec says. The tests do not protect two parts of scenario S315-5.

1. `docs/specs/315-models-per-role.md`, S315-5, hybrid `plan`/`review` stages: with `internal/agenthttp/runner.go:272` changed to accept `refused` whenever `role != ""`, `go test ./internal/agenthttp ./cmd/factoryd` still passes. A regression that accepted a refused Opus plan, or a refused review reading `APPROVE`, would not be caught.
2. S315-5, "a hybrid role with an empty summary fails as `InvalidHybridResponse`": with `strings.TrimSpace(ar.Summary) == ""` removed from `internal/agenthttp/runner.go:269`, `go test ./internal/agenthttp` still passes.

**To satisfy the gate:** add rows in `internal/agenthttp` (the `Hybrid` table in `hybrid_test.go`), tagged `// spec: S315-5`:
- a refused `plan` and a refused `review` whose summary is `APPROVE`: `AgentNotCompleted`, non-retryable, cost charged, nothing pushed;
- a refused hybrid role with an empty summary: `InvalidHybridResponse`, non-retryable, cost charged, nothing pushed.

## Commands

| Command | Exit | Result | Duration |
|---|---|---|---|
| `make setup-agents` | 0 | ok | 8 s |
| `make lint` | 0 | ok | 2 s |
| `make test GO_TEST_FLAGS=-count=1` | 0 | 21 Go packages ok, 444 Python tests passed | 64 s |
| `go test -count=1 -json ./...` | 0 | 1131 pass, 0 fail, 48 skip (no database DSN) | not timed |
| `pytest -q` in `agents/` | 0 | 444 passed | 36 s |
| `make test-e2e` | 0 | ok | 13 s |
| `make test-pg` on own `rv-pg-317` | 0 | 141 pass, 0 skip, 0 fail | 5 s |
| `go test -count=1 -v ./deploy/local` (Docker) | 0 | 9 pass, 0 skip | 1 s |

All 48 skipped names (pgstore 30, pgaudit 11, lander 7) appear as PASS in `pg.log`. Logs are trimmed to the last 300 lines plus `FAIL`, `SKIP` and `panic` lines.

## Mutations (`mutations.log`)

| Mutation | Tests | Result |
|---|---|---|
| refusal reported as `completed` | Python | caught (3 fail) |
| refusal raises, so a 500 is retried | Python | caught (3 fail) |
| refusal drops its cost | Python | caught (3 fail) |
| refusal wins over `budget-exceeded` | Python | caught (3 fail) |
| default model back to `claude-sonnet-5-5` | Python | caught (2 fail) |
| runner accepts `refused` | Go | caught |
| runner makes `refused` retryable | Go | caught |
| runner drops the refused cost | Go | caught |
| Compose frontier default removed | Go | caught |
| runner accepts `refused` for hybrid roles only | Go | **survived** (finding 1) |
| empty-summary check removed | Go | **survived** (finding 2) |
| controls (no mutation), Python and Go | both | pass |

## Spec trace

| Scenario | Then | Tests | Result |
|---|---|---|---|
| S315-1 default model | `claude-sonnet-5-6`, 2/10 | `agents/tests/test_refusal.py` `test_anthropic_default_is_sonnet_5_6` | pass |
| S315-2 explicit model | that model is selected | `test_refusal.py` `test_explicit_model_wins`; `deploy/local/self_profile_test.go` `TestFrontierModelDefaultsToOpus` | pass |
| S315-3 refusal | `refused`, with cost | `test_refusal.py` `test_refused_frontier_role`, `test_refused_single_provider_run` | pass |
| S315-4 refusal over budget | `budget-exceeded` | same two tests | pass |
| S315-5 factory stops | non-retryable, cost carried, nothing pushed; empty hybrid summary is `InvalidHybridResponse` | `internal/agenthttp/runner_test.go` `TestFailureClassification`, `TestFailedAttemptsCarryTheirSpend` | **incomplete**: single-provider path only |
| S315-6 frontier default | `claude-opus-5-6` | `TestFrontierModelDefaultsToOpus` | pass |

## CI on the reviewed head

`go`, `agents`, `compose-demo`, `egress`, `images`, `security` ([run 51578641844](https://github.com/tmorais/software-factory/actions/runs/51578641844)) and `work-item` ([run 51578786216](https://github.com/tmorais/software-factory/actions/runs/51578786216)) pass. `agent-image` is skipped on pull requests.

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 base and link | pass | base `main`; closes only #315; Pillar P04, ADR-0014, Step set; Spec in body and project |
| 2 CI | pass | checks above |
| 3 scope | pass | 14 files, all for #315 |
| 4 invariants | pass | no change to charter, kill switch, budget, workflow or contract; one test fake gained `stop_reason`, no assertion weakened |
| 5 decision hygiene | pass | ADR-0014 and ADR-0021 updated; decision log generator leaves no diff |
| 6 suites | pass | table above |
| 7 spec match | **fail** | findings 1 and 2 |
| 8 hygiene | pass | no secrets or binaries; commits cite P04 ADR-0014 |
| 9 security (ADR-0027) | pass | dispatch `ctx_d31f44ffead1`, Claude Sonnet 5.6, verdict pass for this head, findings introduced: critical 0, high 0, medium 0, low 0. Transcript shows the definition loaded first and the full diff retrieved. Clean checkout: not verifiable; workspace head and reflog never showed the reviewed head |

**Guardrail files:** `AGENTS.md` and `.claude/agents/implementer.md` change only the implementer model pin. Owner comment 8031651759 on #315 (2026-12-24) covers that pin and the Opus 5.6 default with its price and retention; the diff stays within it.

**Not run:** no live Claude call and no Ollama run.
