## Verification of the unchanged implementation on 2026-12-20 UTC

PR #168, issue #163. Reviewed 0c772a827b981ec7a7554356ce56f17c2746cfcc, merge base 62e867a509305dc2342047759bb4b46e1ff62abf. Go 1.26.4 darwin/arm64, Python 3.14.8, Docker 29.5.3. The only change since 737bb22 is the earlier proof below. This confirms the same findings.

|Command|Exit|Pass / fail / skip|Seconds|
|---|---:|---|---:|
|make setup-agents|0|1 / 0 / 0 target|9|
|make lint|0|1 / 0 / 0 target|0 rounded|
|make test|0|20 Go packages and 133 Python tests, see counts below|32|
|make test-e2e|0|1 / 0 / 0 package|8|
|make test-pg on 55168|0|34 / 0 / 0 top-level tests|2|
|go test -race -count=5 ./internal/lander -run 'TestPinnedMergeRetry\|TestKillBeforeEachMerge\|TestProtectionStopsMerge'|1|2 / 1 / 0 distinct tests|2|

Additional Go JSON run including subtests counted 497 passes, 0 failures and 28 skips. All 27 database skips were covered against disposable Postgres. TestStartRefusesBusyConsolePort skipped because port 18088 was occupied. No inference run. Logs retain the last 300 lines plus FAIL, SKIP and panic lines.

|Scenario|Given / When / Then|internal/lander/lander_test.go|Result|
|---|---|---|---|
|S111-1 / S163-1|Lost response, retry must reconcile one pinned write|TestPinnedMergeRetry:532|Race at 61, 575 vs 155|
|S111-2 / S163-2|Flag flips or protection refuses, stop further writes|TestKillBeforeEachMerge:612, TestProtectionStopsMerge:714|Passed|

|Gate|Result|Evidence|
|---|---|---|
|1|Pass|main, #163, P09, ADR-0025, self-hosting, matching parent spec explicitly linked by child|
|2|Pass|[images](https://github.com/tmorais/software-factory/actions/runs/50549591013/job/155975457261), [go](https://github.com/tmorais/software-factory/actions/runs/50549591013/job/155975457190), [agents](https://github.com/tmorais/software-factory/actions/runs/50549591013/job/155975457197), [egress](https://github.com/tmorais/software-factory/actions/runs/50549591013/job/155975457205), [work-item](https://github.com/tmorais/software-factory/actions/runs/50549590975/job/155975456560), [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50549591013/job/155975457055)|
|3|Pass|Lander retry checks, tests, parent spec and reviewer proof|
|4|Pass|Kill checks precede writes, no workflow or policy edits|
|5|Pass|Decision log regeneration clean|
|6|Fail|Race reproduced, console skip remains|
|7|Fail|Child IDs at 531, 611 and 713 lack independent spec tags|
|8|Pass|P09 commits, no credentials or binaries|

# PR #168 · Changes requested

Reviewed 737bb2209959cdc84670f4bdbd26fdbf90de6e60 for #163 against [approved-head landing](../../specs/111-approved-head.md), P09 and ADR-0025. The only parent change is the spec in 6f3d364.

| Scenario | Test | Result |
|---|---|---|
| S111-1 / S163-1 | TestPinnedMergeRetry | Passed normally. Race detector failed in lost-response reconciliation. |
| S111-2 / S163-2 | TestKillBeforeEachMerge, TestProtectionStopsMerge | Passed |

Put the child IDs on separate spec tag lines. S111-3 through S111-6 belong to later work. This diff changes no workflow commands or contracts. No version marker or new replay case is needed here.

The kill check precedes update-branch and every pinned merge attempt. Missing target checks block the default self repo. A custom self repo depends on the target-aware checker wired by factoryd. Protection refusal stops retries and an empty squash SHA returns an error.

## Local verification

Direct make targets lint, test (Go and 133 Python tests), test-e2e and test-pg (isolated Postgres, no skips) each exited 0. All six GitHub checks passed including [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50525690872/job/155900704505).

Claude Code used only local Ollama qwen3.8:27b via the serialized wrapper. All four reported success. Token counts exclude cache reads.

| Target | Wrapper exit | Input / output tokens | Permission denials |
|---|---|---|---|
| lint | 0 | 584 / 453 | 1 extra lint invocation with exit echo |
| test | 0 | 1078 / 309 | 0 |
| test-e2e | 0 | 565 / 197 | 0 |
| test-pg | 0 | 8340 / 455 | 0 |

## Race reproduction

`go test -race -count=5 ./internal/lander -run TestPinnedMergeRetry` exited 1.

~~~
==================
WARNING: DATA RACE
Read at <address> by goroutine 61:
  github.com/tmorais/software-factory/internal/lander.(*ghPR).mergePuts()
      internal/lander/lander_test.go:61 +<address>
  github.com/tmorais/software-factory/internal/lander.TestPinnedMergeRetry.func4()
      internal/lander/lander_test.go:575 +<address>
  testing.tRunner()
      testing.go:2195 +<address>
  testing.(*T).Run.gowrap1()
      testing.go:2260 +<address>

Previous write at <address> by goroutine 65:
  github.com/tmorais/software-factory/internal/lander.(*ghFake).serve()
      internal/lander/lander_test.go:155 +<address>
~~~

Read the PUT count under the fake handler mutex and release it before retrying. Closing the connection does not synchronize access to the records.
