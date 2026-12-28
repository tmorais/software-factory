# Proof of work: PR #329 (closes #328)

| Field | Value |
|---|---|
| PR | #329, cover startup wiring in spec 325 |
| Issue | #328 (Pillar P13, ADR-0024, Step self-hosting) |
| Reviewed SHA | `c7f973fd2243fec3298321c46f7675f5fb65ea67` |
| Merge base | `5725299b02a3ff00675442aa41db24df9baff3ad` |
| Date (UTC) | 2026-12-28 |
| Toolchain | go 1.27.5 darwin/arm64 (go.mod 1.26.0); Python 3.15.3 (system `python3`), 3.14.11 (agents venv); Docker 29.10.2 |
| Route (ADR-0025) | ordinary: all 17 Work Orders in the local store target `tmorais/factory-sandbox`; none refers to this PR, #325 or #328 |
| P13 memory | `.proofs/memory/patterns.md` (reviewed main `433474b8`) is outdated (`git diff --quiet 433474b8 origin/main -- docs/proofs docs/diary` exits 1), so `docs/diary/lessons.md` was read. Applied: record each suite's exit status and take Go counts from `-json` |

Logs are trimmed to the last 300 lines plus every earlier `FAIL`, `SKIP` or `panic` line.

## Commands (reviewer's run at the reviewed SHA)
| Command | Exit | Result | Seconds | Log |
|---|---|---|---|---|
| `make setup-agents` | 0 | venv created | n/a | |
| `make lint` | 0 | pass | 3 | `lint.log` |
| `make test` | 0 | Go packages ok; 489 Python tests passed | 75 | `unit.log` |
| `go test -count=1 -json ./...` | 0 | 1285 passed, 0 failed, 48 skipped (see below) | n/a | `unit-go.log` |
| `pytest -q -rs --junitxml` | 0 | 489 passed, 0 skipped | 45 | `unit-py.log`, `unit-py.xml` |
| `make test-e2e` | 0 | pass | 13 | `e2e.log` |
| `go test -count=1 -json ./...` in `test/e2e` | 0 | 7 passed, 0 skipped | n/a | `e2e-go.log` |
| `make test-pg` (own `rv-pg-329`, removed after) | 0 | 141 PASS lines, 0 skipped, 0 failed | 3 | `pg.log` |
| `make wo-from-spec ISSUE=325 ...` | 2 then 0 | first attempt refused while main CI was running; rerun compiled | n/a | `wocompile.log` |

The 48 skips in the no-DSN `-json` run are all "`FACTORY_TEST_PG_DSN` not set", and all 48 test names passed in
`make test-pg`. The 8 package-level skips are packages without test files. No model or AWS calls.

## Spec trace
exempt: docs-only (the issue says "Docs only"). The PR edits spec 325; its scenarios get tests when #325 is implemented.

| Behaviour verified | Evidence |
|---|---|
| Spec covers startup wiring | Contract names a testable function in `cmd/factoryd`; new S325-4 |
| `omitzero` is stated and works | Contract line; `go.mod` is go 1.26.0 |
| `checked_at` keeps the wall clock | Matches `internal/api/readmodel.go:390`; S325-2 reworded to say time passes between requests |
| Spec compiles into a Work Order | `wo-from-spec` exit 0: units S325-1 to S325-4 |
| Does not close #325 | closing references list only #328 |

**Note for the #325 implementer and reviewer (not a defect that blocks this PR):** S325-4's Then clause has two parts.
A test that only calls the helper still passes if `main` never calls it. Satisfying the scenario needs the second part
checked too: for example the helper builds the `Server` that `main` uses, or a source-level assertion.

The owner's confirmation of the edited spec is recorded only as a coordinator note on #325.

## CI on the reviewed SHA
Run https://github.com/tmorais/software-factory/actions/runs/52401246307: agents, compose-demo, egress, go, images,
security pass; agent-image skipped by the workflow. work-item pass:
https://github.com/tmorais/software-factory/actions/runs/52401246298.
Base `main` CI: https://github.com/tmorais/software-factory/actions/runs/52401185051 (success).

## Gates
| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base `main`; closes only #328, on the project with Pillar, ADR, Step; `Spec: exempt: docs-only` in body and project |
| 2 CI | pass | all required checks green on the reviewed SHA |
| 3 Scope | pass | one file, `docs/specs/325-system-started-at.md`, +10/-4 |
| 4 Invariants | pass | spec text only; no code, contract, policy, workflow or test changes |
| 5 Decision hygiene | pass | no new technology or reversed decision |
| 6 Suite | pass | table above |
| 7 Spec match | pass | exempt: docs-only |
| 8 Hygiene | pass | no secrets or binaries; authored commit cites P13 ADR-0024, the other is a merge of `main` |
| 9 Security | pass | dispatch `ctx_65f0bfbddc97`, verdict pass on `c7f973fd2243fec3298321c46f7675f5fb65ea67`; findings: critical 0, high 0, medium 0, low 0 |

Gate 9 checks: the dispatch is `succeeded` with `claude/claude-sonnet-5-6` across all 11 Runs; its transcript, captured
from the first message, shows it loading its definition with `git show origin/main:.claude/agents/security-reviewer.md`
and reading the whole diff; the report's merge base matches. Its workspace is not the PR branch worktree and neither
its HEAD nor its reflog shows the reviewed head; no earlier dispatch used its terminal. No other security review of
this PR was found. clean checkout: not verifiable.
