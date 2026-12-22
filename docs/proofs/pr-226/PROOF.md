# Proof of work: PR #226 (closes #225)

- Reviewed SHA: 08b49329ea23bf4b2aebf37b658c834f7a9d2c84; merge base: abc9e113a6937d90f0698ff842da79c9aae55c92
- Date (UTC): 2026-12-22. go 1.27.5 darwin/arm64, Python 3.15.3, Docker 29.10.2
- Route (ADR-0025): ordinary PR. No Work Order (store-backed list on :8080 empty), closes only #225.
- P13 memory: docs/diary/lessons.md (nightly brief stale). Lessons: targeted Go race checks, database skips revisited.
- Caveman: caveman_stats available; reported 0 requests at start. Proof active: `<<ccr:ccr_f02aea083d96aace6a75200896fd2aff>>`.
- Logs here are trimmed to the last 300 lines plus every FAIL, SKIP or panic line.

## Gate-6 commands

| Command | Exit | Result | Seconds |
|---|---|---|---|
| make setup-agents | 0 | venv ready | - |
| make lint | 0 | | 3 |
| make test | 0 | Go ok, 197 Python passed | 39 |
| go test -count=1 -json ./... | 0 | 853 pass, 42 skip, 0 fail. All 42 are Postgres cases and each passed in make test-pg | 23 |
| pytest -q --junitxml | 0 | 197 passed | 20 |
| make test-e2e | 0 | ok | 15 |
| go test -race -count=1 ./internal/killswitch/... ./internal/api | 0 | ok | 12 |
| go test -race -count=10 ./internal/killswitch ./internal/api | 0 | ok, no race | - |
| make test-pg (own rv-pg-226, port 55226, removed after) | 0 | 112 PASS, 0 SKIP | 5 |

`make test-integration` was not run: port 8013 belongs to another stack. Equivalent: the same
TestAgainstRealFlagd with only the port replaced (go test -overlay) against own container: exit 0, 1 pass.

## Real flagd (own container rv-flagd-226, loopback, compose image, removed after)

Temporary probes injected with go test -overlay; not committed.

| Check | Result |
|---|---|
| Warm, paused 75 s, 20 concurrent callers (library deadline) | 2800+ checks, 0 not killed, 0 nil errors, max 504 ms, /v1/system 502 ms, flagd not ok |
| Same with FLAGD_DEADLINE_MS=60000 (only the 1 s limit) | 0 not killed, max 1.003 s, /v1/system 1.00 s |
| Self flag turned on while paused | killed while paused; seen by name after unpause |
| Global flag on and off, recovery | seen and recovered, same process |
| Stopped 20 s, then started | killed (PROVIDER_NOT_READY, under 1 ms), recovered |
| Provider startup while paused | init error after 500 ms, checks killed, recovered |
| factoryd binary started while flagd paused (own Temporal container, -agent=fake -store=memory) | listening; 7/7 rows and self row killed, flagd not ok, 0.50 s; all clear after unpause |

Harness note: a bind-mounted flag file is not reloaded under Docker Desktop, so the flag file lived in the
container and was changed with docker cp. Two earlier runs failed on this (first the bind mount, then
two writes in the same second); they are harness failures, not product failures.

## Other probes

- Partly answered check (global "off", class flag never answers): killed with an error in 1.0 s. Expired context, 1000 calls: always killed.
- Abandoned evaluations, provider ignoring ctx: goroutines 5, then 105 with 100 abandoned, then 5 after release.
- #227, hung at startup with no ordering wait: 240 checks without -race and 1200 with -race (5 x 40), 0 not killed, no panic.
  The -race run fails on 23 data race reports, all against flagd Service.Init (the library). The test's wait hides
  only that report; isInitialised false reads as an error, so killed. The wait is described in the test, PR and #227.
- Cache turned back on (mutation): 5 new tests fail, so they detect the defect.

## Non-blocking findings (follow-ups, not fixed here)

1. Evaluations abandoned in read end, but a long hang leaves connections behind. Real paused flagd: goroutines
   8 at baseline, 71 rising to 95 over 78 s with 20 callers, 35 once they stopped (flagd still hung). Accumulation
   run: about one new TCP connection per 100 evaluations (1 warm, then 9, 19, 29, 39, 49, 59 per 1000 checks);
   66 goroutines and 59 connections, unchanged 30 s after recovery. Growth follows the number of checks made
   during the hang. This is new compared with main, where cached reads never reached flagd. A failed dial reads
   as killed, so this is resource use only. HTTP/2 keepalive is out of scope in spec 225.
2. read now evaluates in its own goroutine and the OpenFeature SDK does not recover panics during evaluation (only in event handlers), so a provider panic
   would end factoryd instead of being recovered by net/http or Temporal. None observed. A crash lands nothing.

## Spec trace (docs/specs/225-kill-switch-hung-flagd.md)

| ID | Then | Test (file) | Result |
|---|---|---|---|
| S225-1 | hung after good read: killed with error within 1.5 s | TestHungFlagdAfterGoodReadFailsClosedAndRecovers (internal/killswitch/hung_test.go); real paused container | pass |
| S225-2 | flag turned on: next check killed | TestFlagTurnedOnIsSeenByNextCheck (same) | pass |
| S225-3 | stopped: killed | TestStoppedFlagdFailsClosedAtOnceAndRecovers (same) | pass |
| S225-4 | recovery without new provider | the hung and stopped tests above | pass |
| S225-5 | hung at startup: killed, then recovers | TestFlagdHungAtStartupFailsClosedAndRecovers (same) | pass |
| S225-6 | hard limit and cancellation | TestCheckLimitBounds* (2), TestCancelledCallerIsNeverToldNotKilled, TestAnswerToAnEndedContextIsRefused | pass |
| S225-7 | /v1/system under 4 s, order, all killed, no provider text | TestSystemAnswersWhileFlagdHangs (internal/api/system_hung_test.go) | pass |

## CI on the reviewed SHA

go, agents, compose-demo, images, egress: https://github.com/tmorais/software-factory/actions/runs/50970112859 (all success). work-item: https://github.com/tmorais/software-factory/actions/runs/50970123723 (success).

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base main; closes only #225; project item has Pillar P09, ADR-0012/0025, Step, Spec link |
| 2 CI | pass | all checks green on 08b4932 |
| 3 Scope | pass | kill check, provider constructor, /v1/system, spec and tests only |
| 4 Invariants | pass | kill switch only tightens (no path found looser than main); workflow, policy, charter untouched; integration test change swaps the constructor only |
| 5 Decisions | pass | no new technology or dependency; ADR-0012/0025 unchanged |
| 6 Suite | pass | table above |
| 7 Spec | pass | trace above |
| 8 Hygiene | pass | no secrets or binaries; commits cite P09 ADR-0012 |

Behaviour cost, stated in PR and spec: a flag read without an answer now halts work (library deadline 500 ms
per read, our 1 s limit as backstop).
