# Proof of work: PR #314 (issue #313)

The review was held until the merge queue gave this PR its slot. Head, main, CI, comments and security verdicts were rechecked then, unchanged.
Logs beside this file are trimmed to their last 300 lines plus every FAIL, SKIP or panic line.

- Reviewed head: 790304b7dc89677d1a13059e34defab02cdfd177
- Merge base / main: a046c498323ae91733ede127922a5c01c346f905
- Date (UTC): 2026-12-24T00:21Z
- go: go1.27.5 darwin/arm64
- python3: Python 3.9.6
- Docker: 29.10.2
- Memory (P13): patterns.md is outdated (git diff --quiet against its source f1b7e4af fails), so read docs/diary/lessons.md at origin/main. Applied: database skips revisited (ran test-pg, checked each skip), separate JSON counts, dedicated database port.

## Commands (run in a detached worktree at the head)
| Command | Exit | Counts | Seconds |
|---|---|---|---|
| make setup-agents | 0 | - | 15 |
| make lint | 0 | - | 2 |
| make test | 0 | all Go packages ok; pytest 432 passed, 0 failed, 0 skipped | 81 |
| go test -count=1 -json ./... (unit-go.log) | 0 | 990 pass, 0 fail, 42 skip (Postgres tests; each passed in test-pg) | 38 |
| make test-e2e | 0 | package ok; -json rerun: 7 pass, 0 fail, 0 skip | 16 |
| make test-pg (own container rv-pg-314, port 55314, stopped after) | 0 | 112 PASS, 0 SKIP, 0 FAIL | 4 |
| scripts/ci_performance.py (real, read-only, no --act) | 0 | insufficient data: PR runs n=1, P99 260 s; main n=1, P99 612 s | 5 |
| build_decision_log.py | 0 | no diff | - |

"Insufficient data" is expected right after the baseline moved. It does not show the 360 s objective is met.
make test-verify-image was not rerun by the reviewer (not a gate-6 command; CI covers the images job).

## Spec trace (all in agents/tests/test_ci_performance.py; all 38 tests of the file passed)
| Scenario | Given | When | Then (short) | Test (line) | Result |
|---|---|---|---|---|---|
| S313-1 | a list of run times | percentiles are computed | nearest-rank; none for empty | test_percentile_is_nearest_rank (147) | pass |
| S313-2 | successful, failed, unfinished runs, skipped jobs | the sample is built | only all success/skipped attempt 1; from run creation | test_qualifying_runs (155) | pass |
| S313-3 | a run with several attempts | measured | only attempt 1 decides | test_only_the_first_attempt_counts (168) | pass |
| S313-4 | old runs, over 10 runs, a cache | the sample is built | baseline, window, newest 10, cache | test_baseline_cuts_off_old_runs (179), test_window_and_cache (186), test_stops_after_10_runs_past_the_trend_span (201) | pass |
| S313-5 | fewer than 10 runs | run with --act | insufficient data, exit 0, no writes | test_fewer_than_10_runs_is_insufficient_data (209) | pass |
| S313-6 | 10 or more runs | run | exit 1 over 360 s, 0 at most; push ignored | test_exit_status (218), test_met_writes_nothing_to_github (230) | pass |
| S313-7 | breach and --act | run | one issue; outsider's ignored | test_one_issue_with_the_numbers (256), test_finds_the_open_issue_past_the_first_page (271) | pass |
| S313-8 | an open alert issue | run repeatedly | one comment per UTC date | test_at_most_one_comment_a_day (281) | pass |
| S313-9 | failing or malformed GitHub read | run with --act | exit 2 and no writes; failed write exits 1 | test_api_failure_is_not_a_pass (295), test_unexpected_data_is_not_a_pass (302), test_failed_alert_is_still_a_breach (311) | pass |
| S313-10 | job names with HTML and Markdown | dashboard and issue text written | offline, escaped dashboard; safe issue names | test_dashboard_is_offline_and_escaped (319) | pass |
| S313-11 | make target and plist | read | make never --act; plist hourly, origin/main or nothing | test_make_target_and_launchd_template (452), test_job_runs_origin_main_or_nothing (466) | pass |
| S313-12 | breach and --act | run repeatedly | one proposal per issue | test_one_proposal_per_issue (335), test_an_outsiders_proposal_does_not_stop_the_agent (345), test_no_agent_without_act (352) | pass |
| S313-13 | agent command and export | built | tools, settings, limits, no token, origin/main | test_agent_is_read_only (357), test_export_is_origin_main_not_the_checkout (378) | pass |
| S313-14 | hostile branch, title, job names | prompt built | numbers and declared job names only | test_prompt_holds_only_numbers_and_declared_job_names (398) | pass |
| S313-15 | reply with token, paths, email, mention, marker | posted | token, paths, email, mention, marker removed | test_proposal_is_redacted (409) | pass |
| S313-16 | agent run fails, times out, empty | run again | at most 3 tries, status 1 | test_failed_agent_run_is_retried_three_times (424), test_a_retry_that_succeeds_posts_once (433) | pass |
| S313-17 | another run holds the lock | run with --act | lock: no writes, no agent | test_concurrent_run_does_not_act (443) | pass |
| S313-18 | decision wording, marker job names | comments posted | quoted, labelled, wording removed, no forged marker | test_reply_is_quoted_agent_text_without_authority (494), test_job_names_cannot_forge_a_marker (508) | pass |

Limit: S313-13 asserts the flags passed to claude, not actual file confinement (ADR-0030 discloses this).

## CI on the head
agents	pass	1m11s	https://github.com/tmorais/software-factory/actions/runs/51470724047/job/159058913036	
compose-demo	pass	1m44s	https://github.com/tmorais/software-factory/actions/runs/51470724047/job/159058913125	
egress	pass	2m48s	https://github.com/tmorais/software-factory/actions/runs/51470724047/job/159058913271	
go	pass	3m58s	https://github.com/tmorais/software-factory/actions/runs/51470724047/job/159058912589	
images	pass	1m52s	https://github.com/tmorais/software-factory/actions/runs/51470724047/job/159058913009	
security	pass	4m12s	https://github.com/tmorais/software-factory/actions/runs/51470724047/job/159058913181	
work-item	pass	2s	https://github.com/tmorais/software-factory/actions/runs/51470726044/job/159058916998	
agent-image	skipping	0	https://github.com/tmorais/software-factory/actions/runs/51470724047/job/159058914586	

agent-image is skipped because it runs on push only (#311); it is not a required check. Required: work-item, go, agents, compose-demo, egress, images.

## Gates
| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base main; closes only #313; project P11, ADR-0021, Step "CI observability", Spec matches body; no docs/proofs change |
| 2 CI | pass | all required checks and security green; mergeState CLEAN |
| 3 Scope | pass | 9 files, all serve #313 as amended by the coordinator note and owner approval |
| 4 Invariants | pass | no Go, contract, policy, workflow or ci.yml change; no AWS import or committed credential; the unattended job's lack of a kill-switch check and use of owner logins are owner-approved |
| 5 Decision hygiene | pass | ADR-0030 with door type and fitness function; generator leaves no diff |
| 6 Local suite | pass | table above |
| 7 Spec match | pass | S313-1..18 tagged, assert their Then clause, passed |
| 8 Hygiene | pass | no secret-shaped additions; no binaries; non-merge commits cite P11 and ADR IDs |
| 9 Security | pass | dispatch ctx_5b7a4f92535e, below |

## Gate 9
- Verdict pass on 790304b7, merge base a046c498 (equals git merge-base). Findings: 0 critical, 0 high, 0 medium, 5 low.
- Worker succeeded, claude-sonnet-5-6, not this reviewer or the implementer; only dispatch on its terminal.
- Definition: the worker's live process on its recorded terminal was launched with --agent security-reviewer; its checkout's definition has no diff
  against main. In the transcript, git show origin/main of the definition displayed 20 lines (head), with a full-file diff against it printing nothing.
- Transcript: full merge-base..head diff written and read, then the verdict.
- clean checkout: not verifiable. Worker workspace HEAD and reflog show only a046c498, not the reviewed head.
- Other verdicts: all 10 Runs checked; earlier pass on 93e08947 (ctx_aad4cec2fece); no block; no review running.

## Owner decision
The needs-human question (issuecomment-8011820785) is answered directly by the owner approval (8011973901, approve and add an ADR)
and by the decision (8013721499, option (a)). Neither carries an agent prefix, footer or app attribution. Authorship cannot be proven, because agents post through the same account. Changes since 93e08947 add ADR-0030,
tighten the reply handling, fix the spec wording and move BASELINE to the #311 merge time: within the approval.
The stale needs-human label was removed before the merge.
