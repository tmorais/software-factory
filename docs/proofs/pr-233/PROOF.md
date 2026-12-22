# Proof of work: PR #233 (closes #228)

- PR: https://github.com/tmorais/software-factory/pull/233
- Reviewed SHA: `62df69964a0ab366bd4e62a5e93ba6761ef4f413`
- Merge base: `027cb115d5b4451cbbb7ada60893a018900c8fd2`
- Date (UTC): 2026-12-22
- go1.27.5 darwin/arm64, Python 3.15.3, Docker 29.10.2
- Reviewer: independent Orca worker (Claude), did not write the PR
- Logs are trimmed to the last 300 lines plus every earlier FAIL, SKIP or panic line.
- P13 memory: `docs/diary/lessons.md` (the nightly brief was not present). Lessons applied: targeted Go race checks, database skips revisited, dedicated database port, separate JSON counts.

## Route (ADR-0025)

Confirmed ordinary. Head matched; branch `tmorais/kill-panic-229` belongs to this PR only; it closes only #228; no Work Order was given.
`GET /v1/workorders` on the running local stack returned 200 with no items. Rows come from the store before Temporal visibility is consulted
(`internal/api/readmodel.go:226`), so `temporal_visibility: unavailable` reflects the empty list, not a failed read.
The branch name says 229 because the two issue numbers were swapped in the first brief. #229 is open and untouched.

## Commands

| Command | Exit | Counts | Duration |
|---|---|---|---|
| `make setup-agents` | 0 | - | - |
| `make lint` | 0 | - | 4s |
| `make test` | 0 | Go packages ok; Python 197 passed | 42s |
| `go test -count=1 -json ./...` | 0 | 859 pass, 0 fail, 42 skip | 26s |
| `make test-e2e` | 0 | ok | 16s |
| `go test -count=1 -json ./...` in `test/e2e` | 0 | 4 pass | - |
| `make test-pg` (container rv-pg-233, port 55233) | 0 | 112 pass, 0 fail, 0 skip | 6s |
| `pytest -q --junitxml` | 0 | 197 passed | 16s |
| `go test -count=1 -race -json ./internal/killswitch/... ./internal/api` | 0 | 322 pass | 15s |
| `go test -race -count=20 -run Panic ./internal/killswitch ./internal/api` | 0 | ok | 46s |

The first seven suite runs ran at the same time, each with its own log and exit status. None failed, so nothing was rerun for load.
All 42 skips in the plain Go run are database tests; each one has a PASS line in `pg.log`.

## Tests fail without the fix

With `killswitch.go` taken from main, each new test run alone exited 1 with `panic: secret-panic-value` (`base-*.log`):
`TestProviderPanicFailsClosed`, `TestProviderPanicAfterTimeLimitDoesNotEndProcess`, `TestSystemSurvivesPanickingFlagProvider`.

## Spec trace (docs/specs/228-kill-switch-provider-panic.md)

| Scenario | Given / When / Then | Test | Result |
|---|---|---|---|
| S228-1 | provider panics on global, class or self-hosting flag / `Killed` or `KilledForRepo` / killed with error, value in neither reason nor error | `TestProviderPanicFailsClosed`, `internal/killswitch/panic_test.go:45` | pass |
| S228-2 | check already killed by the time limit / abandoned evaluation panics / process survives | `TestProviderPanicAfterTimeLimitDoesNotEndProcess`, `internal/killswitch/panic_test.go:87` | pass |
| S228-3 | panicking provider / `GET /v1/system` / every row killed with `flag unreadable`, value absent | `TestSystemSurvivesPanickingFlagProvider`, `internal/api/system_panic_test.go:21` | pass |

## Review findings (none blocking)

- A panic cannot read as "not killed". The recover path sends an error, and an ended context still overrides any answer.
- The goroutine cannot block or write twice: the channel holds one value, and the normal send is the last statement, so the recover path runs only when nothing was sent.
- `panic(nil)` is recovered and killed at once. With `GODEBUG=panicnil=1`, or `runtime.Goexit`, no result is sent and the time limit reports killed, without a log line (`probe*.log`; the temporary probe test is not committed).
- The panic value is not in the reason, error, `/v1/system`, audit reason (fixed error text) or log. `debug.Stack()` never renders the value as text; frames may print pointer or scalar argument words in hex, so a scalar passed by value could appear. Strings show as pointer and length only. Judged acceptable.
- The log call runs before the send. A blocking log handler still fails closed through the time limit; a panicking handler would not be recovered (note only).
- The OpenFeature SDK (v1.20.1) holds no lock while calling the provider, so a recovered panic leaves no lock held.
- Time limit, cancellation and no caching: the code after the goroutine is unchanged from #226.
- A first probe run used a provider type that could not be registered and proved nothing; it was replaced by the run in `probe.log`.

## CI on the reviewed SHA

agents, compose-demo, egress, go, images: pass (https://github.com/tmorais/software-factory/actions/runs/50978316515). work-item: pass (https://github.com/tmorais/software-factory/actions/runs/50978316459).

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base main; closes only #228; Pillar P09, ADR-0012, Step self-hosting; PR Spec line and Project Spec field match |
| 2 CI | pass | six checks green on the reviewed SHA |
| 3 Scope | pass | four files: spec, fix, two test files |
| 4 Invariants | pass | kill switch still fails closed; no contract, ceiling, workflow or test weakening |
| 5 Decision hygiene | pass | no new technology or reversed decision; decision log untouched |
| 6 Suite | pass | table above |
| 7 Spec match | pass | S228-1 to S228-3 traced. The issue body does not name the spec file; the issue's Project Spec field and the PR body link it |
| 8 Hygiene | pass | no secrets or binaries; commit cites P09 ADR-0012 |

Not run: the flagd container integration and a local compose demo (another stack holds the ports; CI `compose-demo` passed). No images built, no inference tests.
