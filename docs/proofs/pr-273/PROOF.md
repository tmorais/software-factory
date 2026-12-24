# Proof of work: PR 273

| Field | Value |
|---|---|
| PR / issue | #273 / #266 |
| Reviewed SHA | 239758b2b439dce24d0d624af5bf39cea87b698d |
| Merge base | 91d49259173a27e45a26d48847a2be4095f171f1 |
| Date (UTC) | 2026-12-24 |
| Toolchain | go1.27.5 darwin/arm64; agents venv Python 3.14.11; Docker 29.10.2 |
| Route | ordinary: a read of the local factory API listed 17 Work Orders, all for tmorais/factory-sandbox; none names this PR, branch or issue |

P13 memory: the brief (reviewed main f1b7e4a) was outdated, so `docs/diary/lessons.md` was used. Lesson applied: report
database skips separately and match them to the Postgres run.

## Commands (run by the reviewer at the reviewed SHA)

| Command | Exit | Result | Duration | Log |
|---|---|---|---|---|
| `make setup-agents` | 0 | ready | n/a | local only |
| `make lint` | 0 | clean | 4s | lint.log |
| `make test` | 0 | 435 Python passed; Go packages ok | 78s | unit.log |
| `go test -count=1 -json ./...` | 0 | 1055 pass, 0 fail, 42 skip (database cases; each of the 42 passes in pg.log) | 41s | local only |
| `pytest --junitxml` (`python -P -m pytest`) | 0 | 435 passed | 49s | local only |
| `go test -count=1 -race ./internal/risk/...` | 0 | ok | 8s | race.log |
| `make test-e2e` | 0 | ok; a `-json` rerun gives 7 pass, 0 fail, 0 skip | 17s | e2e.log |
| `make test-pg` (rv-pg-273, port 55273) | 0 | 112 pass, 0 fail, 0 skip | 7s | pg.log |
| `make test-verify-agent-image` (own image tags) | 0 | PASS | 185s | agent-image.log |

Logs are trimmed to the last 300 lines plus any FAIL, SKIP or panic line. Not run: `make test-integration` (needs the
factory stack), `make test-verify-image` and `make security` locally (the `security` CI job is green), and any
model-backed test.

## Spec trace (docs/specs/266-test-runner-isolation.md)

| Scenario | Then | Test | File:line | Result |
|---|---|---|---|---|
| S266-1 | the working directory is not on the import path for either target | `test_make_starts_pytest_in_isolation_from_the_working_directory[test-agents, verify]` | agents/tests/test_make_verify.py:43 | pass |
| S266-2 | every test that ran before still runs | `test_isolation_keeps_every_test_collected` | agents/tests/test_make_verify.py:57 | pass |
| S266-3 | a test tooling change is high and the reason names the rule | `TestTestToolingChangesAreHigh` | internal/risk/rules/tooling_test.go:12 | pass |
| S266-4 | ordinary files keep their rating | `TestOrdinaryFilesDoNotMatchTestTooling` | internal/risk/rules/tooling_test.go:38 | pass |

The verification command is still `make verify`. Its recipe gains `-P`, which is the change #266 asks for, and the
collected test IDs are the same with and without it (S266-2). The sandbox counterpart, tmorais/factory-sandbox#14, is
merged.

## CI on the reviewed SHA

Green: agents, compose-demo, egress, go, images, security
(https://github.com/tmorais/software-factory/actions/runs/51474537990) and work-item
(https://github.com/tmorais/software-factory/actions/runs/51475208427). `agent-image` is skipped on pull requests by
design; the reviewer ran its test locally.

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base `main`; closes only #266; Pillar P07, ADR-0010, Step set; body and project Spec field name the spec |
| 2 CI | pass | required checks green on 239758b |
| 3 Scope | pass | 6 files: Makefile, one scorer rule, tests, spec, one doc row |
| 4 Invariants | pass | policy only gets stricter; charter, kill switch, budget, workflow and forbidden_paths unchanged; no test removed or loosened |
| 5 Decision hygiene | pass | no new technology and no reversed decision |
| 6 Suites | pass | table above |
| 7 Spec match | pass | 4 scenarios, 4 tagged tests, all passed |
| 8 Hygiene | pass | no secrets or binaries; authored commit cites P07 ADR-0010 |
| 9 Security (ADR-0027) | pass | dispatch ctx_dbbe9eba2201, verdict `pass` on 239758b, findings 0/0/0/0 (critical/high/medium/low) |

Gate 9 checks: the dispatch succeeded with model claude-sonnet-5-6, on a terminal with no other dispatch; its transcript
loads the definition from `origin/main` first and reads the whole 233-line diff, byte-identical to the reviewer's; the
report's merge base matches; no other security review of this PR exists. Clean checkout: not verifiable. The worker's
workspace is at the merge base and its reflog does not show the reviewed head.
