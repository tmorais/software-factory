# Proof of work: PR #327 (closes #326)

| Field | Value |
|---|---|
| PR | #327, spec and intent pointer for #325 |
| Issue | #326 (Pillar P13, ADR-0024, Step self-hosting) |
| Reviewed SHA | `f42e04581d48eacb51ddf72c83330d4b4159cab5` |
| Merge base | `a80670d5b19d1a5c1aaeb1c7b8c3ee5e8a01a470` |
| Date (UTC) | 2026-12-28 |
| Toolchain | go 1.27.5 darwin/arm64; Python 3.15.3 (system `python3`); Docker 29.10.2 |
| Route (ADR-0025) | ordinary: 17 Work Orders in the local store, all target `tmorais/factory-sandbox`; none refers to this PR, #325 or #326 |
| P13 memory | `.proofs/memory/patterns.md`, fresh against `433474b8`; applied: record each suite's exit status and take Go counts from `-json` |

Logs are trimmed to the last 300 lines plus every FAIL, SKIP or panic line.

## Commands (reviewer's run at the reviewed SHA)
| Command | Exit | Result | Seconds | Log |
|---|---|---|---|---|
| `make setup-agents` | 0 | venv created | n/a | |
| `make lint` | 0 | pass | 5 | `lint.log` |
| `make test` | 0 | 23 Go packages ok; 472 Python tests passed | 70 | `unit.log` |
| `go test -count=1 -json ./...` | 0 | 1276 passed, 0 failed, 48 skipped (Postgres, no DSN) | 31 | `unit-go.log` |
| `make test-e2e` | 0 | pass | 15 | `e2e.log` |
| `go test -count=1 -json ./...` in `test/e2e` | 0 | 7 passed, 0 skipped | n/a | `e2e-go.log` |
| `make test-pg PG_DSN=...` (own `rv-pg-327`) | 0 | 141 PASS lines, 0 skipped, 0 failed | 7 | `pg.log` |
| `pytest -q -rs --junitxml` | 0 | 472 passed | 36 | `unit-py.log`, `unit-py.xml` |
| `make wo-from-spec ISSUE=325 ...` | 0 | spec compiles; existing pointer passes `ValidatePointer`; tree clean | n/a | `wo-from-spec.log` |

All 48 tests skipped without a DSN appear as passed in `pg.log`.

The first `wo-from-spec` run failed at preflight because CI on `main` was still in progress. It was rerun after that CI run succeeded.

Not run: `make test-console` (no Console change), inference tests (no agent or model change). No Work Order was submitted.

## Spec trace
exempt: docs-only (the issue says "Docs only: no code"). The PR adds a spec for #325; its scenarios S325-1 to S325-3
get tests when #325 is implemented.

| Behaviour verified | Evidence |
|---|---|
| Spec compiles into a Work Order | `wo-from-spec` exit 0: feature, three units S325-1 to S325-3 |
| Pointer record is valid | `ValidatePointer` ran on the existing README (`cmd/wocompile/main.go`) |
| Contract fits `main` | `api.Server` and `api.System` have no start time; `GET /v1/system` is served by `systemHandler`; `cmd/factoryd` builds the `Server` literal. `go.mod` is go 1.26, so a zero `time.Time` can be omitted with `omitzero` |
| Scenarios are testable | All three can run as unit tests on `Server` with no network or model |
| Does not close #325 | `closingIssuesReferences` lists only #326 |

Notes for the implementer of #325 (not defects in this PR):
- `checked_at` comes from `time.Now()`, not `Server.Now`, so S325-2 cannot drive it with an injected clock.
- No scenario covers the `cmd/factoryd` wiring the Contract requires; unit tests would pass without it.
- `omitempty` does not omit a zero `time.Time`.

## CI on the reviewed SHA
Run https://github.com/tmorais/software-factory/actions/runs/52386755694: agents, compose-demo, egress, go, images,
security pass; agent-image skipped by the workflow. work-item pass:
https://github.com/tmorais/software-factory/actions/runs/52386755521.
Base `main` CI: https://github.com/tmorais/software-factory/actions/runs/52386676111 (success).

## Gates
| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base `main`; closes only #326, on the project with Pillar, ADR and Step; `Spec: exempt: docs-only` matches the project field |
| 2 CI | pass | all required checks green on the reviewed SHA |
| 3 Scope | pass | two new Markdown files, 53 lines |
| 4 Invariants | pass | no code, contract, policy, workflow or test change |
| 5 Decision hygiene | pass | no new technology; no decision log change |
| 6 Local suite | pass | table above |
| 7 Spec match | pass | docs-only exemption |
| 8 Hygiene | pass | no secrets or binaries; the authored commit cites P13 and ADR-0024 |
| 9 Security (ADR-0027) | pass | dispatch `ctx_64506ab726e2`, succeeded on claude-sonnet-5-6, head `f42e0458`, 0 findings |

Gate 9 checks: the worker loaded its definition from `origin/main`, saved the diff from the merge base to the full head
and read all of it, and sent this verdict. First dispatch on its terminal; its workspace HEAD and reflog do not contain
the reviewed head; no other security verdict exists for this PR. clean checkout: not verifiable.
