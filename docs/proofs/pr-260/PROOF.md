# Proof of work: PR #260 (closes #235)

- PR: https://github.com/tmorais/software-factory/pull/260 ("P06 ADR-0014: run the agent image test in CI")
- Issue: #235. Project item: Pillar P06, ADR-0014, Step self-hosting, Spec `docs/specs/230-agent-selfhost-toolchain.md`, In Review.
- Reviewed SHA: `ce567c23c9cb22706bd5083a6cbed84711fc8869`. Merge base: `f1b7e4afd1dc48da0a2b960680551bfb5fffd084` (main at review).
- Date (UTC): 2026-12-23. go1.27.5 darwin/arm64, Python 3.15.3, Docker 29.10.2.
- P13 memory: `.proofs/memory/patterns.md` (reviewed main f1b7e4a, fresh). Lesson used: a passing component is not a suite exit, so each command's exit code is recorded on its own.

## Route (ADR-0025): ordinary
Factory order table (`sf-rehearsal` Postgres, read only transaction): 12 orders, all targeting tmorais/factory-sandbox, all terminal, none linked to this PR, branch or issue. The branch does not use the factory `factory/` or `shadow/` naming.

## Commands (run by the reviewer in a detached worktree at the reviewed SHA)
| Command | Exit | Counts | Duration |
|---|---|---|---|
| `make setup-agents` | 0 | n/a | 8s |
| `make lint` | 0 | n/a | 2s |
| `make test` | 0 | Python 256 passed | 40s |
| `make test-e2e` | 0 | 4 passed, 0 skipped (from the `-json` run) | 14s |
| `make test-pg` (own Postgres rv-pg-260) | 0 | 112 passed, 0 failed, 0 skipped | 4s |
| `go test -count=1 -json ./...` | 0 | 897 passed, 0 failed, 42 skipped | separate run |
| `pytest -q --junitxml` | 0 | 256 passed, 0 failed, 0 skipped | 22s |
| `make test-verify-agent-image` | 0 | S230-4, -3, -1, -2 (go, python), PASS | 141s |
| same, with `'pytest>=8'` removed from the image in a scratch worktree | **2 (expected)** | fails at S230-1: `No module named pytest` | 45s |

The 42 Go skips are Postgres cases run without a DSN; each of them passed under `make test-pg`. The image runs used `:verify-test` and `:rv260-broken` tags; no `:local` tag changed. Lint, unit, e2e and Postgres ran at the same time.

## Spec trace (spec 230)
| Scenario | Then (summary) | Test | Result |
|---|---|---|---|
| S230-1 | verify passes in the self-hosting agent | `scripts/test-verify-agent-image.sh:82` | pass (local and CI) |
| S230-2 | broken work fails | `scripts/test-verify-agent-image.sh:87` | pass (local and CI) |
| S230-3 | still the agent | `scripts/test-verify-agent-image.sh:36` | pass (local and CI) |
| S230-4 | default agent unchanged | `scripts/test-verify-agent-image.sh:30`, `agents/tests/test_agent_selfhost.py:27`, `deploy/local/self_profile_test.go:121` | pass |
| S230-5 | only the self-hosting profile selects it | `deploy/local/self_profile_test.go:122` | pass |
| S230-6 | CI runs S230-1 to S230-4 and fails if any fails | `.github/workflows/ci.yml:141` | pass: job succeeded on the reviewed SHA; the same make target exits non-zero on a broken image (local). A broken image was not pushed to a GitHub runner. |

## CI on the reviewed SHA (all success)
| Check | Run |
|---|---|
| agent-image (8m08s) | https://github.com/tmorais/software-factory/actions/runs/51315052048/job/158523744230 |
| go | https://github.com/tmorais/software-factory/actions/runs/51315052048/job/158523744501 |
| agents | https://github.com/tmorais/software-factory/actions/runs/51315052048/job/158523743808 |
| compose-demo | https://github.com/tmorais/software-factory/actions/runs/51315052048/job/158523744585 |
| egress | https://github.com/tmorais/software-factory/actions/runs/51315052048/job/158523744292 |
| images | https://github.com/tmorais/software-factory/actions/runs/51315052048/job/158523744470 |
| work-item | https://github.com/tmorais/software-factory/actions/runs/51318502639/job/158535388196 |

## Gates
| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base main, closes only #235, project fields set, `Spec:` matches |
| 2 CI | pass | table above |
| 3 Scope | pass | one CI job, spec 230 and one line of the local profile doc |
| 4 Invariants | pass | no Go, contract, charter, policy or test change; the job has no secrets and no `env` |
| 5 Decision hygiene | pass | no new technology or reversed decision |
| 6 Suites | pass | commands table |
| 7 Spec match | pass | spec trace |
| 8 Hygiene | pass | no secrets or binaries; commit cites P06 ADR-0014 |

Guardrail (`.github/workflows/`): covered by the [owner confirmation](https://github.com/tmorais/software-factory/issues/235#issuecomment-7989348332): one CI job running `scripts/test-verify-agent-image.sh`. The diff adds exactly that job; no other job, trigger, permission or required check changes.

Security gate: [independent review, pass on the reviewed SHA](https://github.com/tmorais/software-factory/pull/260#issuecomment-7990275468), two low findings on the new job (checkout credential persistence and tag pinning). Not blocking.

## Factory CI interaction (not blocking, follow-up)
"Reports but does not block" holds for the ruleset only. `internal/cicontainer/ci.go` waits for every check run on a factory PR's SHA. A failed `agent-image` counts as a CI failure, and a run still pending after 20 minutes yields `gh:timeout` (on an updated head, `ChecksTimeout`), while this job allows 30. It fails closed, the observed run took about 8 minutes, and no current order targets this repository. The lander itself blocks only on required checks.

## Logs
`lint.log`, `unit.log`, `e2e.log`, `pg.log`, `image.log`, `image-broken.log`: last 300 lines of each, plus every FAIL, SKIP or panic line, sanitized.
