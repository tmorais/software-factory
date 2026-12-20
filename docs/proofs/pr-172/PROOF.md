# Independent review of PR #172

Issue #171. Reviewed `9599bb4ee63a982b2b53525f13f4308e6fffcfab` against `bdd86bd19afc429781aaf13d46eddbdc7071e9f4` on 2026-12-19 UTC.
Go 1.27.5 darwin/arm64, Python 3.9.6 (agents 3.14.8), Docker 29.10.2.

| Command | Exit | Result | Seconds |
|---|---:|---|---:|
| make lint | 0 | Formatting and vet passed | 1 |
| make test | 0 | Go 530 passed, one host skip recovered below. Python 133 passed. Zero failures. | 27 |
| make test-e2e | 0 | 1 passed, 0 failed, 0 skipped | 7 |
| make test-pg | 0 | 68 passed including subtests, 0 failed, 0 skipped | 2 |
| TestStartRefusesBusyConsolePort in Docker | 0 | 1 passed, 0 failed, 0 skipped | 6 |

The pre-task memory brief matched the base. Verified the dedicated Postgres and separate JSON lessons against PRs #58 and #57. Used disposable Postgres on 55172, including for the separate JSON unit count. Stopped it after the runs. Collected Go JSON and Python JUnit separately. Model-free suites, no inference required. Logs keep the last 300 lines plus failures, skips and panics, sanitized.

The host had a listener on 18088. The isolated image initially lacked jq (skip), then lacked the Docker CLI (prerequisite failure). With jq, lsof and docker.io installed in golang:1.26.12-bookworm, the unchanged test and script passed at their original ports in an isolated container with a read-only source mount.

## Spec trace

Spec: exempt: instructions-only documentation

| Check | Method | Result |
|---|---|---|
| All roles consult memory and verify citations before each task | Inspect AGENTS.md lines 5–19 and CLAUDE.md import | Pass |
| Fresh checkout and unavailable memory | Read docs/diary/lessons.md in detached worktree, compare with origin/main and inspect recovery clause | Pass |
| Existing review rules retained | Compare AGENTS.md after inserted section with base | Pass |

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Link | Pass | main, #171 only, project P13, ADR-0002 and ADR-0022, P13-diary-2, matching exemption |
| 2 CI | Pass | Six checks linked below |
| 3 Scope | Pass | Only AGENTS.md, 16 added lines |
| 4 Invariants | Pass | No runtime, testing, work tracking or merge rule change |
| 5 Decisions | Pass | P13-D02 lessons remain advisory, decision log regenerated without changes |
| 6 Local tests | Pass | Independent results above, all skips resolved |
| 7 Spec | Pass | Documentation exemption and manual checks above |
| 8 Hygiene | Pass | P13 and ADR-0002 cited, no secrets or binaries |

## CI at reviewed head
- [images](https://github.com/tmorais/software-factory/actions/runs/50554774868/job/155991619967) passed
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50554774868/job/155991619789) passed
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50554774975/job/155991619778) passed
- [egress](https://github.com/tmorais/software-factory/actions/runs/50554774868/job/155991620015) passed
- [go](https://github.com/tmorais/software-factory/actions/runs/50554774868/job/155991619979) passed
- [agents](https://github.com/tmorais/software-factory/actions/runs/50554774868/job/155991619976) passed
