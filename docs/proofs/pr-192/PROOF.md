# Review of PR #192

**Needs human decision** on [#191](https://github.com/tmorais/software-factory/issues/191#issuecomment-7893980927). ADR-0025 and spec 49 agree. The proposed zero exception changes a cutover guardrail. No waiver, live run or cutover occurred.

Reviewed 76938860ff0991223bed89f14928a6e817efff10 against d22d3927e2d770d97926d0ac66ddd3566cb6e0d7 on 2026-12-20 UTC. Darwin arm64, Go 1.27.5, Python 3.14.8, Docker 29.10.2.

| Spec trace | Evidence |
|---|---|
| #191, exempt (docs-only) | Compared the text in both files and checked row 9 records reverts plus red-main events per 30 days. |
| Manual examples (baseline, factory) | (0,0) and (2,1) pass. (0,1), (2,2) and (2,3) fail. Missing either measurement with the other zero gives unknown. |
| Scope | Experimental status, proposed criteria, rollback and separate cutover approval preserved. Decision log regeneration and diff whitespace checks clean. |

| Gate | Exit | Seconds | Result |
|---|---:|---:|---|
| make lint | 0 | <1 | gofmt and vet passed |
| make test | 0 | 35 | Go 805 passed, 42 database skips. Python 194 passed |
| make test-e2e | 0 | 8 | 4 passed |
| make test-pg | 0 | 2 | 112 passed, zero skips |

Go counts include subtests from separate JSON runs. All 42 skipped names passed on isolated Postgres port 55192. Logs keep the last 300 lines plus all FAIL, SKIP and panic lines. No inference required.

P13 used docs/diary/lessons.md because the brief was absent. Verified the database skip lesson in PR #146's proof and Postgres log.
