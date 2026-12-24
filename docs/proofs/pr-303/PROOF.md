# Proof of work: PR #303 (closes #292)

- PR: https://github.com/tmorais/software-factory/pull/303
- Issue: #292, P07 / ADR-0008
- Reviewed head: `08492d61021893a4ccc58cf6696ee4c4d82e6ffa`
- Merge base: `f1a8439b9cffd66c961c3bfed2f878f6d418898c` (equal to `main` at review time)
- Date: 2026-12-24 UTC
- Tools: go1.27.5 darwin/arm64; Python 3.15.3; Docker 29.10.2
- Spec: docs/specs/292-github-rate-limit.md
- Route (ADR-0025): ordinary PR. The local factory lists 17 Work Orders, all for `tmorais/factory-sandbox`; none refers to this repository, PR, branch, issue or head. Closes only #292.
- Memory (P13): the brief was outdated, so `docs/diary/lessons.md` was used: repeat race checks on changed packages and do not accept Postgres skips.
- Logs are trimmed to the last 300 lines plus every `FAIL`, `SKIP` or `panic` line. Raw logs stay local.

## Commands (run by the reviewer in a detached worktree at the reviewed head)

| Command | Exit | Result | Time |
|---|---|---|---|
| `make setup-agents` | 0 | | |
| `make lint` | 0 | pass | 2s |
| `make test` | 0 | 21 Go packages ok; 435 Python passed | 64s |
| `make test-e2e` | 0 | pass (`go test -json` repeat: 7 pass, 0 skip) | 14s |
| `make test-pg` (rv-pg-303, port 55303, stopped after) | 0 | 141 pass, 0 fail, 0 skip | 5s |
| `go test -race -count=10` forge, lander, agenthttp, risk/... | 0 | pass | |
| `go test -race -count=3` cicontainer | 0 | pass | |
| `go test -count=1 -json ./...` | 0 | 1127 pass, 48 skip | |
| `pytest --junitxml` (agents) | 0 | 435 passed | 36s |

The 48 skips in the plain JSON run are Postgres tests with no DSN; `make test-pg` ran them with no skip. The race runs had no DSN, so the Postgres locker tests did not run under race.

Not run: nothing against real GitHub (limits are simulated with `httptest`); no inference tests (no model-dependent change).

## Regression check for S292-12 to S292-16
In a scratch worktree each fix was removed on its own and its test run. Every run failed on an assertion: clock taken after the reads (S292-12); rate-limit pass-through and bare-429 pass-through on required checks (S292-13); each refused-merge read and the bare-429 polling (S292-14); slot released during the wait (S292-15); deadline judged after the attempt (S292-16).

## Combination with merged work
- #311 CI wait rules: the clock now precedes the reads, so appear grace and timeout only use listings read after they elapsed.
- #302 landing slot: held through a wait and released once (S292-15 and the locker tests).
- #273 and #262 risk rules: the one conflict (`rules_test.go`) keeps the tests of both sides; no line of `main` is removed there.

## CI on the reviewed head
Run https://github.com/tmorais/software-factory/actions/runs/51504918865: `agents`, `compose-demo`, `egress`, `go`, `images`, `security` pass; `agent-image` skipped (runs on `main` only). `work-item` passes in run https://github.com/tmorais/software-factory/actions/runs/51504937599. `main` at `f1a8439b` is green, `agent-image` included (run 51501626556).

## Spec trace

| Scenario | Given / When / Then | Tests | Result |
|---|---|---|---|
| S292-1 | 403, remaining 0 / deadline fits / waits to reset, resends once | `TestPrimaryRateLimitIsWaitedOut` internal/forge/ratelimit_test.go:84 | pass |
| S292-2 | 403 with Retry-After or secondary message / wait does not fit / retryable with delay, no resend | `TestRateLimitThatDoesNotFitIsRetryableWithADelay` internal/forge/ratelimit_test.go:100 | pass |
| S292-3 | permission 403 / request / non-retryable GitHubClientError | `TestPermissionErrorsStayNonRetryable` internal/forge/ratelimit_test.go:129 | pass |
| S292-4 | repeated limits or context end / request / at most 3 resends, capped; context error | `TestRateLimitWaitsAreBounded` internal/forge/ratelimit_test.go:154 | pass |
| S292-5 | rate-limited merge PUT / Land / merged once, never BaseProtection or MergeRejected | `TestRateLimitedMerge` internal/lander/lander_test.go:994 | pass |
| S292-6 | rate-limited write, kill on during wait / wait ends / not resent, KillSwitch | `TestRateLimitedMerge` internal/lander/lander_test.go:994, `TestBeforeResendStopsTheResend` internal/forge/ratelimit_test.go:172, `TestRateLimitedPullRequest` internal/agenthttp/kill_test.go:147 | pass |
| S292-7 | PR open rate limited / deadline fits / PR opened, agent not rerun | `TestRateLimitedPullRequest` internal/agenthttp/kill_test.go:147 | pass |
| S292-8 | token exchange limited / request / same classification; other refusal GitHubAppAuthError | `TestTokenExchangeRateLimit` internal/forge/ratelimit_test.go:182 | pass |
| S292-9 | limit or permission error while scoring or reading checks / converted for Temporal / delay and flag survive | `TestRateLimitedMerge` internal/lander/lander_test.go:994, `TestRateLimitThatDoesNotFitIsRetryableWithADelay` internal/forge/ratelimit_test.go:100, `TestPermissionErrorsStayNonRetryable` internal/forge/ratelimit_test.go:129, `TestRateLimitedRequiredChecksStayRetryable` internal/cicontainer/ci_test.go:516, `TestScoreKeepsGitHubErrorsOutermost` internal/risk/rules/rules_test.go:227 | pass |
| S292-10 | Land waiting / in progress / heartbeats continue | `TestRateLimitedMerge` internal/lander/lander_test.go:994 | pass |
| S292-11 | base moves during merge wait / resend due / updated and reverified, or HeadMoved; kill or failed compare stops | `TestBaseIsCheckedAgainAfterARateLimitedMerge` internal/lander/lander_test.go:1089 | pass |
| S292-12 | runs read before grace, then wait / run appears / judged only on later reads | `TestRateLimitWaitDoesNotAgeAStaleRunListingPastTheGrace` internal/cicontainer/ci_test.go:538 | pass |
| S292-13 | limit on any CI read or page / CI / retryable, never pass or truncation or unknown | `TestRateLimitedListingsStayRetryable` internal/cicontainer/ci_test.go:568, `TestBareTooManyRequestsOnRequiredChecksStaysRetryable` internal/cicontainer/ci_test.go:618 | pass |
| S292-14 | 405 then limited reads / Land / returns limit; bare 429 polled again | `TestRateLimitedReadsAfterARefusedMergeStayRetryable` internal/lander/lander_test.go:1183, `TestBareTooManyRequestsAfterARefusedMergeIsPolledAgain` internal/lander/lander_test.go:1232 | pass |
| S292-15 | Land waiting / second landing / slot not available | `TestRateLimitedMerge / the slot is held through the wait` internal/lander/lander_test.go:1062 | pass |
| S292-16 | 405 then wait past ChecksTimeout / Land / one more attempt before ChecksTimeout | `TestRateLimitWaitAfterARefusedMergeIsFollowedByAnotherAttempt` internal/lander/lander_test.go:1208 | pass |

## Gates

| # | Gate | Result | Evidence |
|---|---|---|---|
| 1 | Base and link | pass | Base `main`; closes only #292; project item has Pillar P07, ADR-0008, Step Hardening; PR body and Spec field name the spec; no other proof files |
| 2 | CI | pass | Required checks green on the reviewed head |
| 3 | Scope | pass | Classifier, its callers, their tests and the spec |
| 4 | Invariants | pass | No change to workflow, charter, budget, policies, workflows or verification command; kill check added before every resend; the removed test lines are only struct field realignment |
| 5 | Decision hygiene | pass | No new technology; decisions directory untouched |
| 6 | Suites | pass | Table above |
| 7 | Spec match | pass | S292-1 to S292-16 tagged and passing; the project item links the spec (the issue body does not repeat the path) |
| 8 | Hygiene | pass | No secrets or binaries; commits cite P07 and ADR-0008 |
| 9 | Security (ADR-0027) | pass | Below |

## Security gate

- Dispatch `ctx_672590ea4101` (task `task_ceeec9823d72`): succeeded, `claude/claude-sonnet-5-6`, a separate worker from the reviewer and implementer.
- Verdict `pass` for head `08492d61021893a4ccc58cf6696ee4c4d82e6ffa`, merge base `f1a8439b9cffd66c961c3bfed2f878f6d418898c`; findings on the change: critical 0, high 0, medium 0, low 3.
- Transcript: ran `git show origin/main:.claude/agents/security-reviewer.md` as its first step (seen in the reviewer's first transcript page; Orca later kept only the tail), then read the diff in ranges 1-560, 561-1080 and 1081-1467. Orca clips result text.
- clean checkout: not verifiable. Its workspace HEAD is `f1a8439b` and its reflog never shows the reviewed head; no earlier dispatch used its terminal.
- All Runs searched: no other security review of this PR on any head.
