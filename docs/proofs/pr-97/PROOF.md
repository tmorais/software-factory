# Proof of work: PR #97 (issue #93), review round 1

- Reviewed SHA: 70d72dc8dd722b6594b0b23620b5735c42f3e394; base main; date 2026-12-18 (UTC)
- Toolchain: go1.27.5 darwin/arm64, Python 3.15.3, Docker 29.10.2
- Logs are trimmed to the final 300 lines plus any FAIL/SKIP/panic lines.

| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test | 0 | Go pass; Python 116 passed |
| make test-e2e | 0 | pass |
| make test-pg (rv-pg-97, port 55097) | 0 | pass, no skips |
| go test ./scripts -v | 0 | 4 tests pass |

## Spec trace
| Scenario | Test | Result |
|---|---|---|
| S93-1 recovery first, bounded fresh ids | scripts/console_demo_test.go TestSubmitBoundedFreshIDs | pass (against a fake API only; live Auto-Fix not run) |
| S93-2 decide only demo orders awaiting-human | TestDecideOnlyDemoOrdersAwaitingHuman | pass |
| S93-3 unsafe environment refused | TestRefusesUnsafeEnvironmentBeforeSubmitting | pass |
| S93-4 repeat keeps previous, bound | TestRepeatKeepsPreviousAndStopsAtBound | pass |

## CI on the reviewed SHA
agents, compose-demo, egress, go, images, work-item: all pass (run 50297599410 and 50297599552).

## Gates
1 base/link: pass. 2 CI: pass. 3 scope: FAIL, the issue asks for an isolated database; the PR uses the shared Postgres (spec "known limits"). 4 invariants: pass. 5 decision hygiene: pass. 6 local suite: pass. 7 spec match: pass for scenarios, but the spec drops an issue requirement. 8 hygiene: pass.

Verdict: changes requested.
