# Proof of work: PR #102 (closes #94)

- Reviewed SHA: 92be3aa10f8a9942f6afd67d89852fc4e2323a26 (base main, round 1)
- Date (UTC): 2026-12-18. Toolchain: go 1.27.5, node 26.10.0, python agents/.venv (3.12+), Docker (local)
- Run in a detached worktree with its own TMPDIR. Postgres: container rv-pg-102 on 127.0.0.1:55102. No model calls; no inference.
- Logs here are trimmed to the last 300 lines plus any FAIL/SKIP/panic lines. Full raw logs are kept locally only.

## Commands
| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test (Go + Python) | 0 | pass; pytest 116 passed |
| make test-console | 0 | pass; 60 tests, 0 fail, 0 skipped |
| make test-e2e | 0 | pass (real in-process Temporal) |
| make test-pg (PG_DSN to rv-pg-102) | 0 | pass; 31 PASS lines, 0 skips |
| scripts tests (in make test, `scripts` pkg) | 0 | ok |

## Spec trace (docs/specs/94-console-overview.md, tests in console/test/overview.test.mjs)
| Scenario | Summary | Test line | Result |
|---|---|---|---|
| S94-1 | 1 landed + 1 pending: total 2, land rate 100% over sample 1, by-status table | :36 | pass |
| S94-2 | partial/empty/unknown never rendered as zero; truncation notice | :54, :82 | pass |
| S94-3 | agent spend labelled sampled lower bound, exclusions stated, null is Unavailable | :101 | pass |
| S94-4 | durations in human units with sample, or Unavailable | :111 | pass |
| S94-5 | error state with Retry; hostile strings stay text | :123, :136 | pass |
| S94-6 | `#/overview` route round-trips; nav link present | :151 | pass |
| S94-7 | live region only replaced, As-of shown; poll and event wiring | :160, :170 | pass |

## CI on the reviewed SHA
Run https://github.com/tmorais/software-factory/actions/runs/50304689277: agents, egress, go, images, compose-demo, work-item all pass.

## Gates
1. Base/link: pass. Base main, Closes #94, project item has Pillar P10, ADR-0015, Step local-14, Spec field set; Spec line matches; no docs/proofs change by the PR.
2. CI: pass (above).
3. Scope: pass. Only console src/public/test and the spec; no server, Caddy, deps or lockfile change. The `tfoot` tag allow-list addition in vnode.ts is used by the totals row.
4. Invariants: pass. No contract/charter/kill-switch/budget/workflow/policy/CI/guardrail files touched; response field names match internal/api/stats.go.
5. Decision hygiene: pass. No new technology; decision-log untouched.
6. Local suite: pass (table above).
7. Spec match: pass. All seven scenarios have tagged tests that passed; no behaviour outside the spec found.
8. Hygiene: pass. No secrets; commit cites P10 and ADRs.
