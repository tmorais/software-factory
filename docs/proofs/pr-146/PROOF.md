# PR #146 · Issue #44 · 2026-12-18 UTC

Reviewed 35f0ad4c1006fd688f0fe1ef0b43f0d399f7687e against eac979a00c80d2414b43e62d8f8e1cc38c9eb098.
Go 1.27.5 darwin/arm64, Python 3.9.6 (venv 3.14.8), Docker 29.10.2.

| Command | Exit | Pass / fail / skip | Seconds |
|---|---|---|---|
| make setup-agents | 0 | ready | 7 |
| make lint | 0 | formatting and vet passed | <1 |
| make test | 0 | Go 442 / 0 / 28, Python 129 / 0 / 0 | 27 |
| make test-console | 0 | 72 / 0 / 0 | 1 |
| make test-e2e | 0 | 1 package / 0 / 0 | 8 |
| make test-pg | 0 | 31 / 0 / 0 | 2 |

Go counts include subtests from a separate JSON run. Database skips in the unit suite ran against isolated Postgres on port 55146. Logs retain the last 300 lines and all FAIL, SKIP and panic lines.

| Scenario | Given / when / then | Tests and locations | Result |
|---|---|---|---|
| S44-1 | With stored and landed orders, old page and CSS requests return 404 without a redirect | TestEmbeddedConsoleRetired (internal/api/console_test.go:187), TestEndToEnd (test/e2e/e2e_test.go:50) | Pass |
| S44-2 | Read a stored order and scrape metrics. State and links survive, sensitive timeline values stay hidden and metrics respond | TestConsoleParity and TestTimelineRedactsAndDegrades (internal/api/console_test.go:214,112), TestMetricsRouteOnlyWhenConfigured (internal/api/stats_test.go:138) | Pass |

The [#145 parity proof](../pr-145/PROOF.md) covers standalone views before retirement. On 5afe793, Chrome opened Fleet and followed a simulated order to detail in a private two-order demo. List, detail, timeline, agent, queue, events, system, stats and metrics returned 200. Legacy pages and CSS returned 404. Compose checks used project rv146, configuration validation and a one-off Postgres version check. The browser used a separate isolated stack on alternate ports. No full local Compose deployment, inference or AWS calls. Optional Grafana panels remain deferred.

The initial review found a stale P10-D06 entry. Only the generated row changed in 35f0ad4. The browser evidence applies unchanged and the local suites ran again.

| Gate | Result | Evidence |
|---|---|---|
| 1 | Pass | main, #44 only, P10 / ADR-0015 / local-14, matching spec and project |
| 2 | Pass | Six checks below |
| 3 | Pass | Embedded UI retired, standalone instructions updated |
| 4 | Pass | JSON and event handlers preserved, URL helper moved intact, retired HTML assertions replaced by API and 404 checks |
| 5 | Pass | Regenerating the decision log leaves a clean tree |
| 6 | Pass | Local results above |
| 7 | Pass | Both scenarios covered in docs/specs/44-retire-console-v0.md |
| 8 | Pass | P10 commits cite ADRs, no credentials or binaries |

## CI on 35f0ad4

- [go](https://github.com/tmorais/software-factory/actions/runs/50394261797/job/155480028707) — SUCCESS
- [egress](https://github.com/tmorais/software-factory/actions/runs/50394261797/job/155480028825) — SUCCESS
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50394261934/job/155480028711) — SUCCESS
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50394261797/job/155480028375) — SUCCESS
- [images](https://github.com/tmorais/software-factory/actions/runs/50394261797/job/155480028681) — SUCCESS
- [agents](https://github.com/tmorais/software-factory/actions/runs/50394261797/job/155480028045) — SUCCESS
