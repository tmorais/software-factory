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
