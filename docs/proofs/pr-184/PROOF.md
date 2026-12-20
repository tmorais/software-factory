# Proof of work: PR #184 (issue #181)

- PR: https://github.com/tmorais/software-factory/pull/184 | Issue: #181 | Reviewed SHA: e1f4c75e26f4d6467f184d937819125c57a52fa7 (head after reviewer update-branch; original f112923)
- Merge base: 3744fbae3abe9fb7ada9023bdda215b86129ce87 (origin/main) | Date (UTC): 2026-12-20
- go1.27.5 darwin/arm64 | Python 3.9.6 (agents venv from make setup-agents) | Docker 29.10.2
- Logs trimmed note: logs are the last 300 lines plus every FAIL/SKIP/panic line.
- P13 memory check: .proofs/memory/patterns.md absent in checkout, so docs/diary/lessons.md read. Lessons applied: "Database skips revisited" (run make test-pg on disposable Postgres, reject skips) and "Dedicated database port" (reviewer-pg.sh port 55184, free).

| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test | 0 | Go 21 packages ok, Python 192 passed |
| make test-e2e | 0 | ok |
| make test-pg (rv-pg-184, port 55184) | 0 | 112 PASS lines, 0 skip, 0 fail |
| TestSelfSlotLocaleIndependent -count=3 | 0 | 3 PASS; pg_database sf_tr_% count after = 0 |

## Spec trace
exempt: test hygiene only, no behaviour change (issue #181, project Spec field). Behaviour verified: the ICU test drops its sf_tr_ database on cleanup (admin conn closes last, DROP error asserted). Covered by TestSelfSlotLocaleIndependent (internal/workorder/pgstore/self_admission_test.go:347), passed 4 times, zero leaked databases. Note: the added tag "spec: S181-1" has no spec file; harmless (exempt).

## CI on reviewed SHA
See https://github.com/tmorais/software-factory/pull/184/checks (agents, compose-demo, egress, go, images, work-item); verified green before merge.

## Gates
1. Base/link: pass. base main, Closes #181, project item has P13/ADR-0025/self-hosting, Spec exempt matches issue; no docs/proofs change besides mine.
2. CI: pass (verified before merge).
3. Scope: pass. One test file, +6/-2.
4. Invariants: pass. Test-only; no contract, charter, workflow, forbidden path or credential change.
5. Decision hygiene: pass. No new tech, decision-log untouched.
6. Local suite: pass. Table above.
7. Spec match: pass (exempt, see above).
8. Hygiene: pass. Commit cites P13; no secrets.
