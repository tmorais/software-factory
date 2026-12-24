# Spec 292: GitHub rate limits are retried, not fatal

| Field | Value |
|---|---|
| Issue | #292 |
| Pillar / ADR | P07 / ADR-0008 |
| Status | Implemented |

## Problem
GitHub reports primary and secondary rate limits with a 403 as well as a 429. `GitHub.do` treated every 4xx except
429 as non-retryable, so a rate limit could fail a Work Order permanently.

## Scope
- **In:** classification of rate-limit responses for REST calls and the installation-token exchange; a bounded wait;
  a retry delay for Temporal; a kill check before anything is resent.
- **Out:** GraphQL limits reported as HTTP 200 with `errors`; git-over-HTTPS limits; pacing or queueing requests to
  avoid limits; any change to workflow steps or retry policies.

## Contract

### What counts as a rate limit
Per GitHub's [rate limit](https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api) and
[best practice](https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api) pages
(read 2026-12-23): status **403 or 429** and at least one of

- a `Retry-After` header,
- `X-RateLimit-Remaining: 0`,
- a body that says `secondary rate limit`.

Any other 403 (a permission error) stays `GitHubClientError`, non-retryable, with the message it had before. A 429
with no evidence stays a plain retryable error and is not resent in place.

### How long
`Retry-After` if it parses; otherwise `X-RateLimit-Reset` when `X-RateLimit-Remaining` is 0; otherwise one minute.
Never less than 1 second, never more than 65 minutes (the primary window is one hour).

### Where the wait happens
`forge.GitHub.do` waits and resends when **all** hold: the context has a deadline; the wait plus a 30 second request
margin fits before it; the wait is under the 65 minute cap; fewer than 3 resends so far. A repeated limit waits at
least twice as long as the previous wait. The wait ends when the context ends. A request is resent only after GitHub
rejected it as rate limited, never after a transport error or a 5xx.

Otherwise it returns a retryable Temporal application error of type `GitHubRateLimited` with `NextRetryDelay` set to
the wait and the `*HTTPError` as its cause, so `errors.As` still finds the status.

- Long activities (RunAgent, AutoFix, RunChecks, Land) heartbeat from `forge.Beat` while `do` waits, and their
  deadlines usually allow the wait.
- Short activities (ScoreRisk, ReportTerminal; 1 minute, no heartbeat) can wait only a few seconds; longer waits
  go to Temporal through `NextRetryDelay`. The risk scorer therefore returns GitHub's application errors unwrapped:
  Temporal reads the delay and the non-retryable flag only from the outermost error.
- The installation-token exchange classifies the same way but never waits itself: it holds the token lock. `do`
  waits outside the lock.

### New seams
- `forge.GitHub.Wait func(ctx, time.Duration) error` — nil means a real timer. `Lander` and `agenthttp.Runner` pass
  their own `Wait` through, for tests.
- `forge.GitHub.BeforeResend func(ctx) error` — runs after every wait; its error ends the request unchanged. The
  runner and the Lander set it to their kill check, so no write is sent on a kill check older than the wait
  (invariant 3).
- The merge PUT pins the PR head, not the base, so before resending it the Lander also checks the base: a compare,
  then the kill check, which stays last. A head that is now behind is not resent; `Land` updates and reverifies it
  as for any moved base (a self-hosted landing then needs fresh approval). If the compare fails or is itself
  limited for too long, nothing is resent and its error keeps its type and delay.
- `forge.IsRateLimited(err) bool` — CI keeps a rate limit retryable instead of `RequiredChecksUnknown`, and the
  Lander returns it instead of polling into `ChecksTimeout`.

## Scenarios

### S292-1: primary rate limit, waited out
- **Given** GitHub answers 403 with `X-RateLimit-Remaining: 0` and a reset time, then succeeds
- **When** a request is made with a deadline that fits the wait
- **Then** the client waits until the reset, resends once and returns the result
- **Test level:** unit

### S292-2: secondary rate limit, wait does not fit
- **Given** a 403 with `Retry-After`, or with only the secondary-limit message
- **When** the wait does not fit the deadline, or there is no deadline
- **Then** the error is retryable, carries the delay and the HTTP status, and nothing is resent
- **Test level:** unit

### S292-3: permission error
- **Given** a 403 with `X-Accepted-GitHub-Permissions` and no rate-limit evidence
- **When** a request is made
- **Then** it fails at once as non-retryable `GitHubClientError` with the permission message
- **Test level:** unit

### S292-4: bounds
- **Given** GitHub keeps rate limiting, or the context ends during a wait
- **When** a request is made
- **Then** at most 3 resends happen with growing waits, each capped; a cancelled wait returns the context error
- **Test level:** unit

### S292-5: rate-limited merge
- **Given** the merge PUT is rate limited
- **When** `Land` runs
- **Then** the PR is merged exactly once (after the wait, or by the activity retry) and the limit is never reported
  as `BaseProtection` or `MergeRejected`
- **Test level:** unit

### S292-6: kill switch during a wait
- **Given** a write was rate limited and the kill switch turns on while waiting
- **When** the wait ends
- **Then** the write is not resent and the error is `KillSwitch`
- **Test level:** unit

### S292-7: finished agent work is kept
- **Given** opening the PR is rate limited after the agent finished
- **When** the activity deadline fits the wait
- **Then** the PR is opened and the agent is not run again
- **Test level:** unit

### S292-8: installation token exchange
- **Given** the token exchange is rate limited
- **When** a request needs a token
- **Then** the same classification applies; an exchange that is refused for another reason stays
  `GitHubAppAuthError`
- **Test level:** unit

### S292-9: the delay reaches Temporal
- **Given** a rate limit or a permission error while scoring risk or reading required checks
- **When** the activity error is converted for Temporal
- **Then** the delay and the non-retryable flag survive, and a rate limit is not `RequiredChecksUnknown`
- **Test level:** unit

### S292-10: heartbeats during a wait
- **Given** the merge is rate limited and `Land` waits
- **When** the wait is in progress
- **Then** activity heartbeats keep arriving
- **Test level:** unit

### S292-11: base moves during a merge wait
- **Given** the merge PUT is rate limited
- **When** `Land` has waited and is about to resend it
- **Then** an unmoved base is merged once; a moved base is updated, reverified and merged once on the new head, or
  refused as `HeadMoved` when self-hosted; a kill switch or a failed base check stops the resend
- **Test level:** unit

### S292-12: a wait does not age a run listing
- **Given** CI read the workflow runs before the appear grace and then waited out a rate limit on the check runs
- **When** a run appeared during the wait
- **Then** grace and timeout are judged only on reads that began after they elapsed, so CI reads again instead of
  passing, timing out or reporting `ChecksNotTriggered` on the older listing
- **Test level:** unit

### S292-13: every CI read and page keeps a rate limit retryable
- **Given** a rate limit on the workflows, the workflow runs (any page), the check runs (any page) or the required
  checks lookup, on the normal or the update path
- **Then** CI returns it, retryable, never a pass, `ChecksTruncated`, `ChecksRepositoryUnknown` or
  `RequiredChecksUnknown`; a 429 that names no wait stays retryable too
- **Test level:** unit

### S292-14: rate-limited reads after a refused merge
- **Given** the merge is answered 405 for pending status checks and the check runs or required checks read is rate
  limited for longer than the wait allows
- **Then** `Land` returns the rate limit and does not keep polling into `ChecksTimeout`. A 429 that names no wait
  is not waited out, so it is polled again
- **Test level:** unit

### S292-15: the landing slot is held during a wait
- **Given** `Land` is waiting out a rate limit
- **Then** no other landing of the same repository gets the slot
- **Test level:** unit

### S292-16: a wait does not use up ChecksTimeout by itself
- **Given** the merge is answered 405 and a wait on the check runs read outlasts `ChecksTimeout`
- **Then** `Land` tries the merge once more, and reports `ChecksTimeout` only if an attempt that began after the
  deadline is refused
- **Test level:** unit

## Non-functional
No new dependency, configuration or metric. Error messages hold what they held before (GitHub's error body, never a
token). Known limits:

- RunAgent and AutoFix run with one activity attempt and the workflow retries them at once, ignoring
  `NextRetryDelay`. If the reset is past the activity deadline while opening the PR, the second attempt runs the
  agent again. Changing that needs a workflow change.
- If `Land` gives up after `update-branch` moved the head, its retry reports `HeadMoved`, as any failure at that
  point already does.
- `Land` keeps the per-repo slot while it waits. Another PR of the same repository that waits longer than
  `SlotTimeout` (30 minutes) fails that activity attempt with a retryable error.
- A wait inside the merge loop counts against `ChecksTimeout` (20 minutes). If an attempt that began after that
  deadline is answered 405 with checks still pending, `Land` ends with `ChecksTimeout`.
- The 405 pending-checks polling in `merge` has the same property as a rate-limit wait without the new check:
  the base is compared before the first PUT, not before each later one. This change leaves that polling as it was.
  A rate-limit wait on a lookup inside it (check runs, required checks) lengthens the interval.
- The doubling between repeated limits exists only inside `do`. With only the secondary-limit message, Temporal
  retries of ScoreRisk are a flat 60 seconds apart.

## Open questions
None.
