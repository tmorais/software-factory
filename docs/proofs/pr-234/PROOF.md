# Proof of work: PR #234 (closes #230)

- PR: https://github.com/tmorais/software-factory/pull/234 (ordinary route: no Work Order; factory Work Order list empty at dispatch)
- Issue: #230. Spec: `docs/specs/230-agent-selfhost-toolchain.md`
- Reviewed SHA: `425759da056d5c1eeaf55e82d3c5f55a339c621e`. Merge base: `9d1a67a3dbab19bc54efcd194fd607f03a10a928`
- Implementer head `4756452`; the two commits above it are GitHub "update branch" merges of main (#232, #233). The PR's own diff is identical across them.
- Date (UTC): 2026-12-22. go1.27.5 darwin/arm64; host `python3` 3.15.3; test venv Python 3.14.11; Docker 29.10.2
- P13 memory: the nightly brief is stale, so `docs/diary/lessons.md` was read. Lesson applied: database skips (a green unit run omits database cases), so `make test-pg` ran separately and its skip count was checked.

Logs here are the last 300 lines plus every `FAIL`, `SKIP` or `panic` line.

## Commands (at the reviewed SHA)

| Command | Exit | Result | Time |
|---|---|---|---|
| `make setup-agents` | 0 | ok (run at `6f317d7`) | - |
| `make lint` | 0 | ok | 2s |
| `make test` | 0 | 21 Go packages ok, 232 Python passed | 36s |
| `go test -count=1 -json ./...` | 0 | 860 pass, 42 skip (database cases without a DSN), 0 fail | - |
| `pytest --junitxml` | 0 | 232 passed, 0 skipped | 16s |
| `make test-e2e` | 0 | ok | 12s |
| `make test-pg` (own Postgres, `rv-pg-234`, port 55234) | 0 | 112 PASS lines, 0 SKIP | 3s |
| `go test -count=1 -v ./deploy/local` | 0 | all `TestSelfProfile*` ran, 0 SKIP | - |

## Image checks (at `6f317d7`; `425759d` adds only #233, which touches the kill switch, its tests and a spec)

| Command | Exit | Result |
|---|---|---|
| `IMAGE=rv-234:agent-selfhost BASE_IMAGE=rv-234:agent scripts/test-verify-agent-image.sh` | 0 | S230-4, S230-3, S230-1, S230-2 (Go and Python) PASS |
| `IMAGE=rv-234:ci make test-verify-image` | 0 | S62 checks PASS; 21 Go packages ok, 232 passed, same result twice |

The install layers were rebuilt fresh (`--no-cache-filter agent,ci-runner-selfhost`). Comparing full `pip list --format=freeze` and `dpkg-query` name=version lists, every package of the default agent is present in `agent-selfhost` at the same version. The only additions are pytest 9.2.0, pluggy 1.7.0, iniconfig 2.3.1 and Pygments 2.21.0. The `rv-234:*` images and containers were removed.

## Container isolation (running containers, `--network none`, compose's flags and environment names, synthetic values)

| Check | default `agent` | `agent-selfhost` |
|---|---|---|
| uid:gid | 10001:10001 | 10001:10001 |
| CapInh/Prm/Eff/Bnd/Amb; NoNewPrivs; Seccomp | all 0; 1; 2 | all 0; 1; 2 |
| Root filesystem | read-only, write denied | read-only, write denied |
| `/tmp` | noexec,nosuid,nodev; exec denied | same |
| `/gotmp` | absent | exec,nosuid,nodev, 1 GiB |
| `/workspace` | writable, exec allowed | writable, exec allowed |
| Go / gcc / cc | none | Go only |
| Environment names | baseline | adds GOCACHE, GOFLAGS, GOMODCACHE, GOPROXY, GOSUMDB, GOTMPDIR, GOTOOLCHAIN, TMPDIR |
| `/ping` | 200 | 200 |

Set-uid binaries from the base image are present in both, unchanged, and neutralised by no-new-privileges.

Networks, proxy, volumes and the environment allowlist: the base compose file is not in the diff, and `TestSelfProfileOverlayChangesOnlyTheAgentToolchain` asserts the rendered service differs only in build target, image tag and the added tmpfs.

ADR-0020 (egress through internal networks and proxies) and P08-D03 (sandboxed execution, egress allow-list, no production credentials) are not contradicted. `/workspace` was already writable and executable in the default agent, so `/gotmp` adds no new kind of capability.

One long-lived `agent-selfhost` container ran the agent's verify three times in a row: exit 0 each time. `/tmp` held 538 MB after each run (Go build cache), `/gotmp` grew 1, 2, 3 MB; container memory was 697 MiB.

## What verify leaves behind (`git add --all` risk)

For a copy of this repo (780 files) and of the `m1-116` sandbox (26 files): a baseline commit in a separate git dir, the agent's verify, then `git status --porcelain --untracked-files=all` with no global excludes. Both exited 0 with **no** modified and no untracked files, and no ignored files either.

A first repo run set `HTTP_PROXY` without compose's `NO_PROXY` and failed 20 Python tests that call localhost. That was a mistake in the reviewer's probe; with the full service environment it passed 232/232.

## Spec trace

| Scenario | Given / When / Then | Test | Result |
|---|---|---|---|
| S230-1 | self-hosting image as compose runs it / verify / passes with GOPROXY=off | `scripts/test-verify-agent-image.sh:81`; `agents/tests/test_agent_selfhost.py:20` | PASS |
| S230-2 | broken Go or Python test / verify / fails and names it | `scripts/test-verify-agent-image.sh:86` | PASS |
| S230-3 | both images / inspect and start / same config, packages present, `/ping` | `scripts/test-verify-agent-image.sh:29` | PASS |
| S230-4 | `agent` target / build / no Go or pytest, same tag | `scripts/test-verify-agent-image.sh:35`; `deploy/local/self_profile_test.go:120`; `agents/tests/test_agent_selfhost.py:27` | PASS |
| S230-5 | render with and without overlay / compare / only target, tag, tmpfs differ | `deploy/local/self_profile_test.go:121` | PASS |

## CI on the reviewed SHA

All pass: agents, compose-demo, egress, go, images ([run](https://github.com/tmorais/software-factory/actions/runs/50982804180)) and work-item ([run](https://github.com/tmorais/software-factory/actions/runs/50982804257)).

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 base and link | pass | base `main`; closes only #230; project Pillar P03, ADR-0025, Step, Spec set |
| 2 CI | pass | six checks green |
| 3 scope | pass | 9 files, all serving #230 |
| 4 invariants | pass | no contract, charter, kill switch, budget, workflow or credential change; existing assertions in `self_profile_test.go` unchanged (only the render helper was split) |
| 5 decisions | pass | no new technology (Go toolchain already adopted by spec 62); decision log untouched |
| 6 suites | pass | table above |
| 7 spec | pass | trace above |
| 8 hygiene | pass | no secrets or binaries; commit cites P03 ADR-0025 |

## Not run, and follow-ups

- `test-verify-agent-image` is not in CI (`.github/` is a guardrail path); wiring it in is a follow-up.
- No Work Order was run through a live stack; the running stack was not touched. No model calls were made.
- Pre-existing and out of scope: `agent-upgrader` has no `mem_limit` or `pids_limit`, and its `/tmp` now holds the Go build cache in memory.
