# Proof of work: PR #301 (issue #300)

- PR: https://github.com/tmorais/software-factory/pull/301 · Issue: https://github.com/tmorais/software-factory/issues/300
- Reviewed SHA: `0aab2cc0635522623a9a7ba43bff7d1cad949271` · Merge base: `488d17b31c40de6a227e95fea21dd1277b1cd0d4` (`main` at review)
- Date (UTC): 2026-12-23
- go1.27.5 darwin/arm64 · system Python 3.15.3, agents venv Python 3.14.11 · Docker 29.10.2
- Change: makes the published port bindings in the local Compose files consistent (P08, ADR-0014). 2 files, +24/-1.

**Memory (P13):** `.proofs/memory/patterns.md` (reviewed main `f1b7e4a`) is outdated by the AGENTS.md check, so the source is `docs/diary/lessons.md`. Applied: dedicated per-PR Postgres port, and check that database skips run elsewhere.

**Route (ADR-0025):** ordinary. The local factory's full Work Order list (17 orders, visibility `ok`) targets only `tmorais/factory-sandbox`. A read filtered to this repository returned no items with visibility `unavailable`, so the full list is the evidence. The PR closes only #300.

## Commands (run by the reviewer in a detached worktree at the reviewed SHA)

The suites ran at the same time. Logs keep the last 300 lines and every FAIL, SKIP and panic line.

| Command | Exit | Pass / fail / skip | Seconds | Log |
|---|---|---|---|---|
| `make setup-agents` | 0 | n/a | 8 | (not kept) |
| `make lint` | 0 | clean | 3 | lint.log |
| `make test` | 0 | Go 21 packages ok; Python 330 / 0 / 0 | 59 | unit.log, unit-py.xml |
| `go test -count=1 -json ./...` | 0 | 913 / 0 / 42 (with subtests) | 28 | unit-go.log |
| `make test-e2e` | 0 | 1 package ok | 15 | e2e.log |
| `go test -count=1 -json ./...` in `test/e2e` | 0 | 7 / 0 / 0 | - | e2e-go.json |
| `make test-pg` (`rv-pg-301`, port 55301) | 0 | 112 / 0 / 0 | 7 | pg.log |

All 42 unit-run skips are database tests, and each passed by name in `make test-pg`.

## Guard test, in a scratch copy (guard.log)

| Input | Expected | Result |
|---|---|---|
| Previous port line | test fails | exit 1 |
| New port line | test passes | exit 0 |
| Temporary non-conforming port in each of the `evals`, `github-app` and `selfhost` Compose files | test fails | exit 1 each |

## Not run

- `make test-integration`: it uses the fixed port 8013, which a running stack this review did not start already holds.
- `make run`: the live stack was not touched.
- Race detector: the change adds no concurrent code.

## Spec trace

exempt: local Compose port binding, no factory behaviour change (issue #300 states it).

| Behaviour | Test | Result |
|---|---|---|
| Each published port in `deploy/local/docker-compose*.yml` has the `127.0.0.1:` prefix | `TestComposePortBindingsAreConsistent`, `deploy/local/telemetry_test.go:89` | pass |
| `flagd` stays reachable for its users | By reading: services use `flagd:8013` on the Compose network; host clients and the integration test default to `localhost:8013`. CI `compose-demo` | pass |

## CI on the reviewed SHA

Run https://github.com/tmorais/software-factory/actions/runs/51410976154: `go`, `agents`, `agent-image`, `images`, `egress`, `compose-demo` pass. Run https://github.com/tmorais/software-factory/actions/runs/51410976443: `work-item` pass.

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | Base `main`; closes only #300; project item has Pillar P08, ADR-0014, Step Hardening, Spec exempt |
| 2 CI | pass | All checks above green |
| 3 Scope | pass | One port line and one guard test, as the issue asks |
| 4 Invariants | pass | No contract, charter, kill switch, budget, workflow or AWS change; no test weakened |
| 5 Decision hygiene | pass | No new technology; no decision reversed |
| 6 Suites | pass | Table above |
| 7 Spec match | pass | Exempt: configuration only |
| 8 Hygiene | pass | No secrets or binaries; commits cite ADR IDs |
| 9 Security | pass | Below |

**Gate 9:** dispatch `ctx_690fb997d99f`, succeeded, `claude-sonnet-5-6`, not the reviewer or implementer. Its transcript shows one task, the definition loaded from `origin/main`, and the whole diff read before the verdict (the transcript view clips long output). Report header matches repository, PR, dispatch, head and merge base. Verdict: **pass**; findings on this change: critical 0, high 0, medium 0, low 0. Its workspace is at the merge base and its reflog does not show the reviewed head; no earlier dispatch on its terminal. No other security verdict for this PR was found. `clean checkout: not verifiable`.
