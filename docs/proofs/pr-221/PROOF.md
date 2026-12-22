# Proof of work: PR #221

| Field | Value |
|---|---|
| PR / issue | #221 / #218 (P09, ADR-0025, step self-hosting) |
| Reviewed SHA | f9ebbc8482e55ffd714c2734716738fa5a0b1053 |
| Merge base | 4a887cb5992ea48ae6d003d902e3153b6c83eabc |
| Date (UTC) | 2026-12-22 |
| Toolchain | go 1.27.5 darwin/arm64; Python 3.15.3 (system), 3.14.11 (agents venv); Node v26.15.1; Docker 29.10.2 |
| Verdict | Pass, merge |

## Route (ADR-0025)
Ordinary PR. The branch is `tmorais/console-self-kill-218`, not a `factory/<Work Order ID>` branch. The PR and issue name no
Work Order, the issue has no comments, and the coordinator dispatch records direct creation by an Orca implementer.
Factory store records were not read: no factory stack was running and the review did not start one.

## P13 memory
`.proofs/memory/patterns.md` is absent in this worktree, so `docs/diary/lessons.md` was read. Lesson applied: a green unit
run can omit database cases, so skips were counted and matched by name against `make test-pg`.

## Commands (at the reviewed SHA, first run of each, no reruns)
`lint`, `test`, `test-e2e`, `test-console` and `test-pg` ran concurrently after `setup-agents`.

| Command | Exit | Counts | Seconds |
|---|---|---|---|
| make setup-agents | 0 | n/a | 7 |
| make lint | 0 | gofmt and go vet clean | 3 |
| make test | 0 | Go: 844 pass, 42 skip (Postgres cases, see below); Python: 197 pass | 40 |
| make test-e2e | 0 | 4 pass, 0 skip | 15 |
| make test-console | 0 | 79 pass, 0 fail, 0 skip | 4 |
| make test-pg (rv-pg-221, port 55221) | 0 | 112 pass lines, 0 fail, 0 skip | 3 |
| go test -count=1 -json ./... (counts) | 0 | 844 pass, 0 fail, 42 skip | 23 |
| e2e go test -json (counts) | 0 | 4 pass | 16 |
| pytest --junitxml | 0 | 197 pass | 16 |

The 42 skipped names (30 pgstore, 11 pgaudit, 1 lander) need `FACTORY_TEST_PG_DSN`; all 42 names appear as PASS in `pg.log`.
Logs here are the last 300 lines plus every FAIL, SKIP or panic line.

## Spec trace (docs/specs/218-console-self-hosting-kill.md)
Test file: `console/test/self-hosting-kill.test.mjs`.

| Scenario | Given / When / Then | Test (line of `test(`) | Result |
|---|---|---|---|
| S218-1 | killed:false / render / "active", also with no class rows | an explicit killed:false is active (:30) | Pass |
| S218-2 | killed:true / render / "killed", not unknown | killed:true is killed and not unknown (:38) | Pass |
| S218-3 | any error value / render / "killed", unknown, server text if non-empty string | a present error is never active (:43) | Pass |
| S218-4 | field missing / render / "killed", unknown | a missing field is killed and unknown (:54) | Pass |
| S218-5 | not an object or non-boolean killed / render / "killed", unknown | a malformed value is killed and unknown (:60) | Pass |
| S218-6 | HTML payload in error / decode and render / inert text node | an HTML payload in the error renders inert (:69) | Pass |

## Extra checks
- **Mutations** (temporary, restored, 79/79 afterwards): decoder returns active on bad input, 4 tests fail; decoder
  ignores a present error, 2 fail; view uses `killed !== true`, 1 fails; view ignores `error`, 1 fails.
- **Real browser** (playwright-cli, loopback stub of `/v1/system`): killed renders "killed" with empty detail, `{killed:false}`
  renders "active", error renders "killed / State unknown: flag unreadable". The only console errors were 404s for
  `/v1/events`, which the stub does not serve. Screenshots are kept with the local raw logs.
- **Existing assertions:** unchanged; the only test file in the diff is new.
- **Against spec 156 and `internal/api/readmodel.go`:** the server sends `killed: true` for a missing checker or an
  unreadable flag, and `error` only on evaluation failure. The Console shows both as killed.

## Non-blocking observations (pre-existing, outside #218)
- Per-class rows decode `killed` as `=== true`, so a malformed row renders "active".
- The System view neither polls nor follows the stream, so a shown state can be stale until reload. Relevant to the #116 drill.

## CI on the reviewed SHA
| Check | Result | Run |
|---|---|---|
| go | pass | https://github.com/tmorais/software-factory/actions/runs/50955661505/job/157305601076 |
| agents | pass | https://github.com/tmorais/software-factory/actions/runs/50955661505/job/157305600527 |
| compose-demo | pass | https://github.com/tmorais/software-factory/actions/runs/50955661505/job/157305601134 |
| egress | pass | https://github.com/tmorais/software-factory/actions/runs/50955661505/job/157305600809 |
| images | pass | https://github.com/tmorais/software-factory/actions/runs/50955661505/job/157305600882 |
| work-item | pass | https://github.com/tmorais/software-factory/actions/runs/50955661597/job/157305600820 |

## Gates
| # | Gate | Result | Evidence |
|---|---|---|---|
| 1 | Base and link | Pass | base main; closes only #218; project item has P09, ADR-0025, self-hosting and the spec link; `Spec:` line in body; no proof files in the diff |
| 2 | CI | Pass | six checks green on f9ebbc8 |
| 3 | Scope | Pass | decoder, type, view, new test and spec; no Go, API or policy change |
| 4 | Invariants | Pass | kill state display fails closed; no enforcement, contract, workflow or credential change |
| 5 | Decision hygiene | Pass | no new technology or dependency; decision log untouched |
| 6 | Full suite | Pass | table above |
| 7 | Spec match | Pass | S218-1 to S218-6 traced; no diff behaviour outside the spec |
| 8 | Hygiene | Pass | no secrets or binaries; commit cites P09 and ADR-0025 |

## Caveman
`caveman_stats` at the start reported 0 requests. Compaction was active in tool output, e.g. `<<ccr:ccr_8adecf38822d54cf5d01eb0a880c7b01>>`.
