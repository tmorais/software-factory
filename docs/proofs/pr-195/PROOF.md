# Review of PR #195 · Issue #194 · 2026-12-21 UTC

Reviewed 4c4c3494072d252a5c674e2914b155565ac39fab against merge base c76aa7bfbdeea568deb2f49a5487343342426670. Ordinary PR. Both local Work Orders targeted simulated/wave-zero.
Go 1.27.5, Python 3.9.6 (agent environment 3.14.8), Docker 29.10.2.

## Local checks

Command | Exit | Passed | Failed | Skipped | Seconds
---|---|---|---|---|---
make setup-agents | 0 | setup | 0 | 0 | 8
make lint | 0 | vet | 0 | 0 | 1
make test | 0 | 805 Go and 196 Python | 0 | 42 database | 36
make test-e2e | 0 | 1 package | 0 | 0 | 12
make test-pg | 0 | 112 | 0 | 0 | 2

Separate Go JSON counts include subtests. All 42 skipped names passed on isolated Postgres at port 55195. Python JUnit confirmed 196 passes. Logs retain the last 300 lines plus FAIL, SKIP and panic lines. Live runs and inference were outside #194.

## Spec trace

Exempt: docs-only inventory. The results below verify the inventory. Full deterministic coverage remains open under #114.

Scenario | Given, when and expected outcome | Check | Result
---|---|---|---
S49-1 through S49-18 | Compare source scenarios with numbered regression rows and headings | Numbering and content review in docs/specs/114-self-regression.md lines 39–56 and 61 onward | All 18 mapped
S49-4 | Scan all tracked test source for IDs and verify admission test | internal/api/self_profile_test.go:73 TestSelfAdmissionClass | Passed, only existing S49 tag
S114-1 through S114-19 | Compare test names and tags to inventory | Source scan and declaration checks at rows 39–57 | No S114 tags. One source tag, 11 untagged cases and seven missing flows
S114-19 | Compare feature and refactor pointer requirements with decision 6 | docs/specs/49-self-hosting.md:421 and docs/specs/70-wo-compiler.md:40 | B2 includes missing and invalid records and no output on failure

## Gates

Gate | Result | Evidence
---|---|---
1 Link | Pass | main, closes only #194, P13, ADR-0025, self-hosting, matching parent spec and docs exemption
2 CI | Pass | Six checks on the reviewed commit listed below
3 Scope | Pass | Only the requested spec and inventory. B1 covers admission and Temporal, B2 covers compilation, review and outcomes
4 Invariants | Pass | No runtime, test, verification or guardrail edits
5 Decisions | Pass | ADR-0025 retained, no new technology
6 Local | Pass | Four commands green with all database cases accounted for
7 Trace | Pass | Docs exemption on #194, 18 source scenarios and one intent pointer case
8 Hygiene | Pass | Clean diff check, no credentials or binaries, P13 and ADR cited

## CI
- [agents](https://github.com/tmorais/software-factory/actions/runs/50786204141/job/156724811833) pass
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50786204141/job/156724812211) pass
- [egress](https://github.com/tmorais/software-factory/actions/runs/50786204141/job/156724812173) pass
- [go](https://github.com/tmorais/software-factory/actions/runs/50786204141/job/156724812155) pass
- [images](https://github.com/tmorais/software-factory/actions/runs/50786204141/job/156724812170) pass
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50786805795/job/156726814563) pass
