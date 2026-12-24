# Proof of work: PR #285 (issue #278)

- PR: https://github.com/tmorais/software-factory/pull/285
- Issue: https://github.com/tmorais/software-factory/issues/278
- Reviewed SHA: `394c39788e427b04cc65ed2afa7b2ce0d9d0877c`
- Merge base (and main): `a63d475171527dbb56703d5a2e3a83cb84534aa1`
- Date (UTC): 2026-12-24T19:00:23Z
- go1.27.5 darwin/arm64 (images build with go1.26.12), Python 3.15.3 (images 3.13.18), Docker 29.10.2
- Route: ordinary PR. The factory's records held no Work Order for this repository (read on the first head of this review).
- Logs here are trimmed to the last 300 lines plus earlier FAIL, SKIP and panic lines.

## Commands on the reviewed SHA

| Command | Exit | Counts | Time |
|---|---|---|---|
| `make setup-agents` | 0 | | 8s |
| `make lint` | 0 | | 6s |
| `make test` | 0 | 472 Python passed; Go packages ok | 88s |
| `go test -count=1 -json ./...` (rerun alone) | 0 | 1219 pass, 48 skip, 0 fail; every skip is a Postgres case that passed in `pg.log` | 25s |
| `make test-e2e` | 0 | 7 pass, 0 skip (counted by a separate `-json` run) | 19s |
| `make test-pg` (own Postgres `rv-pg-285`) | 0 | 141 pass, 0 fail, 0 skip | 11s |
| `make test-intake` | 0 | 84 pass, 0 fail, 0 skip | 50s |
| `go test -count=1 -v ./deploy/local/` | 0 | 9 pass, 0 skip | 7s |
| `go test -race -count=1` on intake, api, forge | 0 | 430 pass, 0 skip | 12s |
| `make test-verify-agent-image` (own tags) | 0 | PASS | 257s |
| `make test-verify-image` (own tag), in parallel | **2** | see below | 144s |
| `make test-verify-image` (own tag), alone | **2** | see below | 73s |
| same target on `main` at a63d475 | 0 | 21 Go packages ok, 444 passed | |
| this head, script copy with `tar --no-xattrs` | 0 | 23 Go packages ok, 472 passed, PASS | |
| decision log generator | 0 | worktree clean afterwards | |

### Failures and reruns

1. **`make test-verify-image` fails on this machine.** It printed `FAIL: tree had .git` both times. That message is wrong:
   the container echoed `NO_GIT_OK` and `make verify` exited 0. The output is about 96 KB, almost all
   `tar: Ignoring unknown extended header keyword` warnings from macOS file attributes, so `grep -q` exits early,
   `echo` takes SIGPIPE (141) and `pipefail` turns the match into a failure. The PR does not change the script, and
   `main` happened to pass in one run. With only `--no-xattrs` added in a throwaway copy, every assertion of the
   script passed on this head. **The unmodified target never passed here.** It is not one of the gate 6 commands and CI
   does not run it. Already tracked in #280.
2. **One skip in the parallel run.** `TestStartRefusesBusyConsolePort` skipped because port 18088 was in use:
   `make test` and the `-json` run were running this package at the same time. It passed alone, and the whole
   `-json` suite was rerun alone (row above).

## CI on the reviewed SHA

Run https://github.com/tmorais/software-factory/actions/runs/51645880226 : `go`, `agents`, `compose-demo`, `egress`,
`images`, `security` passed; `agent-image` skipped on pull requests by design. `work-item` passed
(https://github.com/tmorais/software-factory/actions/runs/51645880104).

## Sandbox check (S278-21)

- **Run by:** the owner, on 2026-12-24, on head `077cfd023be6572c4a50b5a50e07a4bcf0dadb66`, not on the reviewed head.
  The agent, CI, risk and lander were fakes, with a throwaway owner token.
- **Two runs.** The owner typed the approval in the first run. That run stopped because the GitHub App lacked a
  permission. The owner fixed it, and the second run published the stored approval without a new one. The owner
  confirmed this in the coordinator chat: "yes, I approved it. There was an issue with the App permission in GH. I
  fixed it and in the second run it went through."
- **Head of the first run:** inferred, not recorded. The second run overwrote its log. The script refuses to start
  unless the worktree is at the expected head, whose default is 077cfd02.
- **Seen:** https://github.com/tmorais/factory-sandbox/issues/18, created by `tmorais-software-factory[bot]` at
  18:30:52Z, label `bugfix`, marker `cand-588df55321e1796b`, the only intake issue in the repository (checked by the
  reviewer). Candidate `promoted`. `make audit-verify`: "audit chain OK: 3 events".
- **Why it still holds for 394c3978.** No non-test file under `internal/intake` or `cmd/factoryd` changed. The shared
  GitHub client did (#303): it can now wait out a rate limit and resend. On the success path it sends the same requests
  (same method, URL, headers, body and redirect refusal). It resends only if the wait plus 30 s remains before the
  deadline, and the publisher's whole deadline is 30 s, so an intake request is never resent. The token exchange
  never waits. `TestRateLimitedCreateIsNotResent` guards the create.

## Spec trace

Spec: docs/specs/278-feedback-intake.md

| Scenario | Given / When / Then | Test (file:line) → result |
|---|---|---|
| S278-1 Record a signal | Given an empty inbox ; when the owner posts a valid signal ; then the response is 201 and one candidate exists in state `new` with one signal | `TestIntakeAPI` internal/api/intake_test.go:116 → pass<br>`RecordSignal` internal/intake/intaketest/intaketest.go:171 → pass |
| S278-2 The same signal twice | Given a stored signal ; when it is posted again with the same `source` and `external_id` ; then the response is 200 with the same candidate ID, and the signal count does not change | `TestIntakeAPI` internal/api/intake_test.go:122 → pass<br>`SameSignalTwice` internal/intake/intaketest/intaketest.go:186 → pass |
| S278-3 Concurrent reports of one problem | Given an empty inbox ; when 20 signals with one `group_key` and different `external_id` values are posted at the same time ; then one candidate exists with 20 signals | `ConcurrentReports` internal/intake/intaketest/intaketest.go:197 → pass |
| S278-4 Approve publishes the exact text | Given a `new` candidate ; when the owner approves it with a title, body, class and target ; then one issue exists whose title and body equal the approved text, plus the marker line and the class label, and the candidate is `promoted` with the issue number | `TestApprovePublishesTheExactText` internal/intake/publisher_test.go:129 → pass |
| S278-5 Stale revision | Given a candidate that received evidence after the owner read it ; when the owner decides with the earlier revision ; then the response is 409, the state does not change and nothing is published | `StaleRevision` internal/intake/intaketest/intaketest.go:222 → pass |
| S278-6 Only the owner | Given a request with no token, an unknown token or the reviewer token ; when it calls any intake endpoint, reads included ; then the response is 401 or 403, no feedback text is returned, and a refused decision leaves an `intake.denied` record (bounded as in S278-24) | `TestIntakeOnlyTheOwner` internal/api/intake_test.go:53 → pass |
| S278-7 Crash after the issue was created | Given an `approved` candidate whose issue was created but not recorded ; when the publisher runs again ; then it finds the issue by marker and App author, records it and creates none | `TestFindIssueByMarkerAndAuthor` internal/forge/issues_test.go:17 → pass<br>`TestLookupToleratesAHostClockAhead` internal/intake/content_test.go:91 → pass<br>`TestPrivateEvidenceAfterACrashStillRecordsTheIssue` internal/intake/private_test.go:87 → pass<br>`TestCrashAfterCreateDoesNotCreateAgain` internal/intake/publisher_test.go:190 → pass |
| S278-8 A copied marker | Given an issue by another author that contains the candidate's marker ; when the publisher looks for the candidate's issue ; then it ignores that issue | `TestFindIssueByMarkerAndAuthor` internal/forge/issues_test.go:17 → pass<br>`TestCopiedMarkerIsIgnored` internal/intake/publisher_test.go:268 → pass |
| S278-9 Kill switch | Given `factory-kill-intake` or the global flag is on, or cannot be read ; when the owner approves a candidate ; then the candidate stays `approved` and nothing is published. It is published once after the flags are readable and off | `TestKillFlagWithFlagd` internal/intake/flagd_test.go:28 → pass<br>`TestKillSwitchStopsPublishing` internal/intake/publisher_test.go:280 → pass |
| S278-10 Audit unavailable | Given the audit sink refuses writes ; when the owner approves a candidate ; then the candidate stays `approved` with its event unsent, and nothing is published until the event is stored | `TestAuditUnavailableBlocksPublishing` internal/intake/publisher_test.go:313 → pass |
| S278-11 Rejected content | Given approved text that matches a secret pattern, or a target outside `FACTORY_INTAKE_TARGETS` ; when the owner approves ; then the response is 422, names the rule and not the match, and nothing is published | `TestTargetRemovedAfterApprovalIsNotPublished` internal/intake/publisher_test.go:163 → pass<br>`TestRejectedContentAndPrivate` internal/intake/publisher_test.go:340 → pass |
| S278-12 Private candidate | Given a candidate marked `private` ; when the owner approves it ; then the response is 409 and nothing is published | `TestRejectedContentAndPrivate` internal/intake/publisher_test.go:362 → pass |
| S278-13 Declined stays declined | Given a `declined` candidate with a `group_key` ; when the same problem is reported again ; then it stays `declined` and its signal count rises | `DeclinedStaysDeclined` internal/intake/intaketest/intaketest.go:310 → pass |
| S278-14 Duplicate and snoozed candidates | Given candidate B marked `duplicate` of A, and a `snoozed` candidate C ; when new evidence arrives for B and for C ; then B's evidence is shown on A, and C returns to `new` | `DuplicateAndSnoozed` internal/intake/intaketest/intaketest.go:320 → pass |
| S278-15 Purge | Given a candidate closed 90 days ago ; when the daily purge runs, and the same signal is then posted again ; then its raw text is gone, its IDs and fingerprint remain, and the repeated signal answers 200 without storing text | `Purge` internal/intake/intaketest/intaketest.go:357 → pass |
| S278-16 Never a real AWS account | Given AWS credentials in the environment and in `~/.aws`, or an endpoint that is not local ; when `factoryd` starts with `-intake=dynamodb` ; then it refuses the endpoint. With a local endpoint, requests are signed with the generated key only, and no proxy is used | `TestBuildIntakeFailsStartupInsteadOfFallingBack` cmd/factoryd/intake_test.go:33 → pass<br>`TestRefusesEndpointsThatAreNotLocal` internal/intake/aws/store_test.go:23 → pass<br>`TestSignsWithTheGeneratedKeyOnly` internal/intake/aws/store_test.go:40 → pass |
| S278-17 Import guard | Given the repo's packages ; when the architecture test runs ; then only `aws` packages import the AWS SDK, only `cmd/factoryd` may also reach it through them, and a direct import in `cmd/factoryd` fails | `TestAWSViolations` internal/archtest/aws_imports_test.go:46 → pass |
| S278-18 Transaction conflict | Given a store whose first write loses a transaction conflict ; when a signal is recorded ; then the write is retried and the signal is counted once | `TestTransactionConflictIsAConflict` internal/intake/aws/store_test.go:75 → pass<br>`TestConflictIsRetriedAndCountedOnce` internal/intake/publisher_test.go:389 → pass |
| S278-19 Daily cap | Given 50 candidates created today from one source ; when another signal would create a candidate ; then the response is 429. Evidence for an existing candidate is still accepted | `TestIntakeAPI` internal/api/intake_test.go:163 → pass<br>`DailyCap` internal/intake/intaketest/intaketest.go:398 → pass |
| S278-20 Restart | Given a recorded candidate ; when the database container is removed and created again ; then the candidate is still there | `TestCandidateSurvivesContainerRecreation` internal/intake/aws/restart_test.go:22 → pass |
| S278-21 Sandbox end to end | Given the Compose stack with the `intake` profile and the GitHub App ; when the owner adds an entry and approves it with the `make` targets ; then one issue exists on `tmorais/factory-sandbox`, and `make audit-verify` passes | manual, see below |
| S278-22 Private evidence after approval | Given an `approved` candidate whose issue has not been created ; when private evidence attaches to it ; then the candidate becomes `private` and returns to `new`, its stored approval is discarded, an audit event records it, and nothing is published. A later `approve` answers 409 as in S278-12 | `PrivateEvidenceWithdrawsTheApproval` internal/intake/intaketest/intaketest.go:236 → pass<br>`TestPrivateEvidenceBeforeTheClaimStopsThePublish` internal/intake/private_test.go:58 → pass<br>`TestPrivateEvidenceAfterTheClaimStillRecordsTheIssue` internal/intake/private_test.go:72 → pass<br>`TestPrivateEvidenceAfterACrashStillRecordsTheIssue` internal/intake/private_test.go:87 → pass<br>`TestPrivateEvidenceAndACreateThatMadeNoIssue` internal/intake/private_test.go:115 → pass<br>`TestPrivateEvidenceOnAPromotedCandidate` internal/intake/private_test.go:134 → pass |
| S278-23 Values from the command line stay literal | Given a `make intake-*` value in the `NAME=value` form that holds make or shell syntax ; when the target runs ; then nothing runs and the CLI receives the text as written. With `MAKECMDGOALS` set by the user the target is refused | `test_command_line_values_are_literal_and_run_nothing` agents/tests/test_intake_make.py:53 → pass<br>`test_environment_values_are_literal_and_run_nothing` agents/tests/test_intake_make.py:65 → pass<br>`test_a_one_letter_name_runs_nothing` agents/tests/test_intake_make.py:98 → pass<br>`test_a_user_set_goal_list_is_refused` agents/tests/test_intake_make.py:112 → pass |
| S278-24 Refused requests are bounded in the audit chain | Given many refused requests from callers without the owner token ; when they arrive within one minute ; then every request is refused, one `intake.denied` event is recorded per status, and the next recorded one carries the number suppressed. A refusal of the owner's own request is always recorded. The record is written even if the client disconnects, within a short timeout | `TestDenialIsRecordedAfterTheClientIsGone` internal/api/denial_context_test.go:31 → pass<br>`TestDenialWindowCarriesTheSuppressedCount` internal/api/denials_test.go:11 → pass<br>`TestIntakeDenialsAreBounded` internal/api/intake_test.go:90 → pass |
| S278-25 Invisible characters in text to be published | Given approved text with a character the owner would not see as written: a control character (a carriage return outside CRLF included), a format character, a line or paragraph separator, a private-use or unassigned code point, or an invisible character. A zero-width joiner between emoji and U+FE0F after an emoji are accepted ; when the owner approves ; then the response is 422, names the code point and its position and never the text, and nothing is published. Secret patterns are also matched with invisible characters removed - Unassigned means unassigned in the Unicode version the Go toolchain ships, so newer emoji are refused until it moves | `TestInvisibleFormatCharactersAreRejected` internal/intake/content_test.go:28 → pass<br>`TestHiddenCharactersAreRejected` internal/intake/content_test.go:104 → pass<br>`TestOrdinaryTextAndEmojiAreAccepted` internal/intake/content_test.go:136 → pass |
| S278-26 A redirect on a write | Given GitHub answers the issue creation with a redirect ; when the publisher creates the issue ; then the redirect is not followed, no issue is created anywhere, and the candidate stays `approved` for a later try | `TestIssueWritesDoNotFollowRedirects` internal/forge/redirect_test.go:13 → pass<br>`TestRedirectedCreateStaysInTheTarget` internal/intake/content_test.go:57 → pass |
| S278-27 A known signal turns private | Given a recorded signal ; when the same signal is posted again with `private` ; then the candidate becomes `private` in one write, under the rules of S278-22. No later signal makes it public | `RepeatedSignalMarkedPrivate` internal/intake/intaketest/intaketest.go:271 → pass |
| S278-28 Publish needs an explicit target | Given `intake-decide ACTION=approve` without `TARGET=`, or `intake-decide` with `TARGET` only in the environment ; when the target runs ; then it fails with a clear error and sends nothing | `test_approve_needs_an_explicit_target` agents/tests/test_intake_make.py:79 → pass<br>`test_an_exported_target_is_refused_for_a_decision` agents/tests/test_intake_make.py:127 → pass |

S278-21 is manual (see above).

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base `main`; closes only #278; item has P02, ADR-0028, step "Intake A", Spec field and `Spec:` line |
| 2 CI | pass | every required check green on 394c3978 |
| 3 Scope | pass | full diff read; the later changes are the merge resolution (Makefile `.PHONY` and `lint`), the CI guard step and its test, one publisher test and the ADR status |
| 4 Invariants and guardrails | pass | only AWS guard change is the approved `cmd/factoryd` import exemption; no charter, policy or workflow-determinism change; kill flag fails closed. Both `ci.yml` steps are covered: the intake test step by the owner's comment on #278, the AWS container check by the owner's "approved" at 2026-12-24T19:14:03Z directly under the question (https://github.com/tmorais/software-factory/pull/285#issuecomment-8043690517) |
| 5 Decision hygiene | pass | ADR-0028 accepted with the owner's comment linked; decision log matches the generator |
| 6 Own suite run | pass | `lint`, `test`, `test-e2e`, `test-pg` and `test-intake` green; the extra `test-verify-image` failure is disclosed above |
| 7 Spec match | pass | 27 scenarios have tagged tests that passed; S278-21 run by the owner |
| 8 Hygiene | pass | pattern matches are a fake test value and the scanner's own patterns; no binary files; commits cite pillar or ADR, or are merges |
| 9 Security (ADR-0027) | pass | dispatch `ctx_63596e933e3e`, `claude-sonnet-5-6`, succeeded, verdict pass on 394c3978, merge base a63d475, 0 high, 0 medium, 3 low; the transcript shows the definition loaded from `origin/main` and the diff read from line 1 to the end; the earlier block on 6764db08 has each finding reported fixed; clean checkout: not verifiable |

## Not run

Egress check, `make test-console`, `make test-temporal-restart`, `make test-integration`, live model calls.
