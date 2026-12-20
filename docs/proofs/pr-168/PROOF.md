# Proof of work: PR #168 (closes #163)

PR #168, issue #163 (parent #111), reviewed SHA ebd873bae32f32f4be10d9565191a76b350fafe7, merge base 128d504cd6a3b9c386375af885c99e44ef6a8edf (main), 2026-12-20 UTC. Go 1.27.5 darwin/arm64, Python 3.15.3, Docker 29.10.2. Logs are trimmed to the last 300 lines plus FAIL, SKIP and panic lines. This proof replaces the earlier proof commits on the branch. This is the third implementer attempt; the owner approved the third round.

## Commands

|Command|Exit|Result|
|---|---|---|
|make lint|0|pass|
|make setup-agents|0|pass|
|make test|0|21 Go packages ok, 0 FAIL; 161 pytest passed|
|make test-e2e|0|1 package ok|
|make test-pg (rv-pg-168, port 55168)|0|106 PASS lines, 0 skips, 0 FAIL|
|go test -race -count=5 ./internal/lander|0|pass, no data race|
|go test -race -count=5 -run 'TestPinnedMergeRetry\|TestKillBeforeEachMerge\|TestProtectionStopsMerge' -v|0|3 tests x 5 runs, all PASS|

No inference test was run (none needed). Nothing was blocked.

## Previous findings

- Data race in lander_test.go: fixed. The fake exposes putsSnap, calls and updates that read under its lock. The race run is green. The existing tests changed only from `p.mergeCalls` to `p.calls()` with the same assertions.
- One spec tag per line: fixed. Lines 597-598 (S111-1, S163-1), 678-679 and 781-782 (S111-2, S163-2).
- Conflict with main: resolved. mergeStateStatus CLEAN, base is current main.

## Spec trace (docs/specs/111-approved-head.md; S111-3..6 belong to #164)

|Scenario|Summary|Test|File:line|Result|
|---|---|---|---|---|
|S111-1 / S163-1|Pending then pass pins each PUT; push before entry gives zero PUTs; head 409 ends HeadMoved; lost response reconciles with no extra PUT; other head or missing squash sha fails|TestPinnedMergeRetry (6 subtests)|internal/lander/lander_test.go:599|PASS|
|S111-2 / S163-2|Global, class or self kill or evaluation error stops before the next PUT with non-retryable KillSwitch; missing self checker fails closed; other repo unaffected; slot released|TestKillBeforeEachMerge (8 subtests)|internal/lander/lander_test.go:680|PASS|
|S111-2 / S163-2|Protection 405 returns BaseProtection, no retry|TestProtectionStopsMerge|internal/lander/lander_test.go:783|PASS|

## CI on ebd873b (all green)

[egress](https://github.com/tmorais/software-factory/actions/runs/50651067666/job/156292523898), [go](https://github.com/tmorais/software-factory/actions/runs/50651067666/job/156292523907), [images](https://github.com/tmorais/software-factory/actions/runs/50651067666/job/156292523995), [agents](https://github.com/tmorais/software-factory/actions/runs/50651067666/job/156292523978), [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50651067666/job/156292523676), [work-item](https://github.com/tmorais/software-factory/actions/runs/50651067729/job/156292523953)

## Gates

|Gate|Result|Evidence|
|---|---|---|
|1 Base and link|Pass|base main, Closes #163, project item has P09, ADR-0025, self-hosting, Spec set; Spec line in body|
|2 CI|Pass|six checks green on this SHA|
|3 Scope|Pass|lander.go, lander_test.go, spec 111, proof only|
|4 Invariants|Pass|checkKill before update-branch and every MergePR, fails closed with non-retryable KillSwitch; no workflow, charter, policy or contract change|
|5 Decision hygiene|Pass|no ADR needed, decision log untouched and regeneration clean|
|6 Full suite|Pass|see Commands|
|7 Spec match|Pass|every in-scope scenario has a passing test|
|8 Hygiene|Pass|no secrets, no binaries, commits cite P09 and ADR-0025|
