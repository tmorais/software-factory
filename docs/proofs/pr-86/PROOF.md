# Independent review of #86 · issue #85

2026-12-17 UTC · reviewed 6314b1b1e1774a5b2d0af56a8c593cfe2b3fe9a7 · base f4a5b9a37d92ab7e649f66c2b58b333128e38ab7

Go 1.27.5 darwin/arm64, Python 3.14.8 in the test environment (system python3 3.9.6), Docker 29.8.1.

| Command | Exit | Pass / fail / skip | Seconds |
|---|---|---|---|
| make lint | 0 | 2 checks / 0 / 0 | 3 |
| make test with FACTORY_TEST_PG_DSN | 0 | 339 Go tests including subtests and 102 Python / 0 / 0 | 28 |
| make test-e2e | 0 | 1 package / 0 / 0 | 7 |
| make test-pg | 0 | 31 top-level tests / 0 / 0 | 2 |
| bash tools/hybrid-pilot/verify-console.sh | 0 | 39 / 0 / 0 | 1 |

The default unit run delegates database coverage to test-pg. I also repeated the unit suite with the database enabled on port 55086. Logs retain the last 300 lines plus failure, skip and panic lines. No live model calls.

| Scenario | Input → fmtTime output | Test in console/test/format.test.mjs | Result |
|---|---|---|---|
| S85-1 | 03:04:05 at +03 → 00:04:05 UTC on Jan 2 | fmtTime formats timezone offset correctly (6) | Pass |
| S85-2 | Empty → unknown | fmtTime handles empty string (14) | Pass |
| S85-3 | Invalid → unchanged | fmtTime preserves invalid timestamp (19) | Pass |

| Gate | Result | Evidence |
|---|---|---|
| 1 Tracking | Pass | main, #85, P03, ADR-0010, Hybrid pilot, matching spec |
| 2 CI | Pass | Six linked checks below |
| 3 Scope | Pass | Guide, profile, verifier, spec and regression tests only |
| 4 Invariants | Pass | No runtime, policy, contract or existing test changes |
| 5 Decisions | Pass | ADR-0002 and ADR-0010 allow interactive harness choice. Decision log clean after regeneration |
| 6 Suites | Pass | Detached checkout, dedicated Postgres, green compose-demo |
| 7 Spec | Pass | All three scenarios exercised |
| 8 Hygiene | Pass | Pillar references, no credentials or binaries |

## Hosted checks

- [agents](https://github.com/tmorais/software-factory/actions/runs/50048959827/job/154290134482) pass
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50048959827/job/154290134432) pass
- [egress](https://github.com/tmorais/software-factory/actions/runs/50048959827/job/154290133858) pass
- [go](https://github.com/tmorais/software-factory/actions/runs/50048959827/job/154290134159) pass
- [images](https://github.com/tmorais/software-factory/actions/runs/50048959827/job/154290134452) pass
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50048959793/job/154290135300) pass
