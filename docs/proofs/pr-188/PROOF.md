# Proof of work: PR #188 (closes #164)

- PR #188, issue #164, reviewed SHA 376539db7c0d05c0e4e8c304dd74b1fd5d780190 (after `gh pr update-branch`; implementer SHA 9c5a625 was BEHIND), merge base 6e3703ea5f1b
- Date: 2026-12-20 UTC. go1.27.5 darwin/arm64, Python 3.9.6 (agents venv 3.12+), Docker 29.10.2
- Logs trimmed to last 300 lines plus FAIL/SKIP/panic lines.

## Commands
| Command | Exit | Result |
|---|---|---|
| make lint | 0 | go vet clean |
| make test | 0 | Go: 803 pass, 0 fail, 42 skip (Postgres cases, no DSN; covered below); Python 161 passed |
| make test-e2e | 0 | pass (includes TestApprovedHeadReplay) |
| make test-pg (rv-pg-188, port 55188) | 0 | pass, 0 skips |

## Spec trace (docs/specs/111-approved-head.md)
| Scenario | Test | Result |
|---|---|---|
| S111-3 / S164-1 admit only current approval | TestApprovedHeadEvidence (playbook/approved_head_test.go:34), TestLandingEvidence (lander/lander_test.go:855) | pass |
| S111-4 / S164-2 base update cannot inherit approval | TestUpdatedHeadNeedsApproval (lander/lander_test.go:890) | pass |
| S111-5 / S164-3 repair invalidates evidence | TestUpdatedHeadRepeatsReview (playbook/lander_autofix_test.go:47), TestApprovedHeadReplay (e2e:122) | pass |
| S111-6 / S164-4 history and terminal outcomes | TestLandingTerminalEvidence (approved_head_test.go:131), TestApprovedHeadReplay (e2e:120) | pass |

## CI on reviewed SHA
agents, compose-demo, egress, go, images, work-item all pass: https://github.com/tmorais/software-factory/actions/runs/50663619719

## Gates
1. Base/link: pass. Base main, `Closes #164`, project Pillar P09, ADR-0025, Step self-hosting, Spec set and matching.
2. CI: pass, all six checks green.
3. Scope: pass. Only Go code, tests, one replay fixture; no stray files.
4. Invariants: pass. Workflow change versioned with `approved-head-v1`; no time/rand/goroutines added; kill switch fails closed (late KillSwitch halts); no charter, schema, policy, forbidden_paths or credential changes.
5. Decision hygiene: pass. No new technology; decision-log untouched.
6. Local suite: pass (table above).
7. Spec match: pass. Every S164-n has a tagged, passing test.
8. Hygiene: pass. Fixture scanned for secrets; commit cites P09 and ADR-0025.
