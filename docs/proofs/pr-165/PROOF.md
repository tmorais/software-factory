# Proof of work: PR #165 (closes #160)

- PR: https://github.com/tmorais/software-factory/pull/165 ; issue #160 ; spec docs/specs/160-self-slot.md
- Reviewed SHA: 6341bc85d591fbaf7242ed22f59201bd9097b199 (after `gh pr update-branch`, merge of main 43ef131); merge base 43ef131
- Date (UTC): 2026-12-20
- Toolchain: go version go1.27.5 darwin/arm64 | Python 3.15.3 | Docker version 29.10.2, build 57d3ebd
- Logs trimmed to the final 300 lines plus every FAIL/SKIP/panic line.
- Owner chat instruction (2026-12-20): no third review round. Two open findings from round 2 are accepted by the owner and listed below with follow-ups; they are not merge blockers.

## Commands
| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test | 0 | pass (Go all ok; Python 133 passed, venv built via make setup-agents) |
| make test-e2e | 0 | pass |
| make test-pg (PG_DSN to throwaway postgres:17) | 0 | pass, 0 FAIL/SKIP lines |

Postgres note: container rv-pg-165 (port 55165) already existed from an earlier review and was not started by this run, so it was left untouched. A separate throwaway container rv-pg-165b on port 55765 was used instead and then stopped.

## Spec trace (docs/specs/160-self-slot.md)
| Scenario | Summary | Test | Location | Result |
|---|---|---|---|---|
| S160-1 | Two API instances race distinct/case-variant self IDs: one 202, one 409, one row, one start; unrelated target succeeds; duplicate ID keeps conflict | TestSelfAdmissionRace, TestSelfSlotMigrationRefusesCollisions | internal/workorder/pgstore/self_admission_test.go:122, :329 | pass |
| S160-2 | Release only after known outcome: refusal and each terminal status free slot once; uncertain start stays reserved and reconciled; stale updates never reopen | TestSelfRelease, TestSelfStartOutcome, TestSelfRefusalRelease, TestTemporalFindRun, TestClassifyStart, SetStatusNeverRegresses | pgstore/self_admission_test.go:169,226,283,306; api/api_test.go:195; api/temporal_start_test.go:34; storetest/storetest.go:125 | pass |

## Accepted open findings (owner, not blocking)
1. InvalidArgument start ambiguity can free a self-run slot (safety invariant gap): follow-up #180.
2. ICU test leaks a database per successful run: follow-up #181.

## CI
Checks on 6341bc8 were pending when this proof was written; they must be green before merge (pinned to the post-proof head).

## Gates
1 Base/link: pass (base main, Closes #160, project Pillar P13, ADR-0025, Step self-hosting, Spec set; no docs/proofs change vs main other than this proof)
2 CI: pending at proof time, re-checked before merge
3 Scope: pass (spec docs, api, pgstore, workorder only)
4 Invariants: pass (no workflow.go/charter/policy/guardrail change; see accepted finding 1)
5 Decision hygiene: pass (no new tech, decision-log untouched)
6 Full suite: pass (table above)
7 Spec match: pass (table above)
8 Hygiene: pass
