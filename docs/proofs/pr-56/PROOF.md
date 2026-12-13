# Proof of work: PR #56 (closes #54, sub-issue of #49)

- Reviewed SHA: ed61743d3f3a860ecb50a9102083d5890c856b90
- Merge base: a01fdaa (main at review time)
- Date (UTC): 2026-12-13
- Toolchain: go version go1.27.5 darwin/arm64; Python 3.9.6; Docker version 29.8.1, build 4a63305
- Logs are trimmed to the last 300 lines plus every FAIL, SKIP and panic line (none occurred).
- Note: the first make test-pg attempt failed only because host port 55432 was occupied; it was re-run on port 55456 and passed (pg.log is the passing run).

| Command | Exit | Result |
|---|---|---|
| make lint | 0 | pass |
| make test | 0 | pass (Go all ok, pytest 60 passed) |
| make test-e2e | 0 | pass |
| make test-pg (throwaway postgres:17-alpine) | 0 | pass (incl. TestPGLockerSerializesAcrossPools) |

## Spec trace
exempt: docs-only, Draft spec (scenarios S49-1..18 marked future, no tests yet by design). Behaviours verified: the spec adds only docs/specs/49-self-hosting.md; charter ceilings (feature/refactor A2, bugfix A3, dependency/CVE/flaky/migration A4) match internal/workorder/charter.go; intent_ref pattern ^aidlc/spaces/ matches the schema; HumanGateTimeout 72h matches internal/playbook/types.go; every owner choice sits under Open questions as a recommendation.

## CI on reviewed SHA
- go: https://github.com/tmorais/software-factory/actions/runs/49146773636/job/151184178558
- agents: https://github.com/tmorais/software-factory/actions/runs/49146773636/job/151184178568
- compose-demo: https://github.com/tmorais/software-factory/actions/runs/49146773636/job/151184178572
- egress: https://github.com/tmorais/software-factory/actions/runs/49146773636/job/151184178622
- images: https://github.com/tmorais/software-factory/actions/runs/49146773636/job/151184178364
- work-item: https://github.com/tmorais/software-factory/actions/runs/49146773715/job/151184178534

## Gates
1. Base and link: pass (base main, Closes #54, project item has Pillar/ADR/Step/Spec)
2. CI: see merge comment (verified green before merge)
3. Scope: pass (one added docs file; no .github, .claude, AGENTS.md, CLAUDE.md)
4. Invariants: pass (no code touched)
5. Decision hygiene: pass (no new tech; ADR deferred to owner approval, stated in spec)
6. Test suite run by reviewer: pass (table above)
7. Spec match: exempt, docs-only Draft spec
8. Hygiene: pass (no secrets; commit cites P13 and ADRs)
