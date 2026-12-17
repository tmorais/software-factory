# PR #91 · Local telemetry isolation

Closes #73. Reviewed bcfa82c7befc1e703edcd1e07f7cbca33694fd90 against merge base a88de16ab20e9c375f60b61b9f81b05fda473205 on 2026-12-17 UTC. Go 1.27.5 darwin/arm64, Python 3.14.8, Docker 29.10.2.

| Reviewer command | Exit | Passed | Failed | Skipped | Seconds |
|---|---|---|---|---|---|
| make lint | 0 | 1 check | 0 | 0 | 1 |
| make test | 0 | 369 Go including subtests and 104 Python | 0 | 0 | 18 |
| make test-e2e | 0 | 1 Temporal | 0 | 0 | 7 |
| make test-pg | 0 | 68 including subtests | 0 | 0 | 2 |

Postgres ran on loopback port 55091 and was removed. Local Go JSON and pytest JUnit results supplement the make outputs. Committed logs retain the last 300 lines plus all FAIL, SKIP and panic lines after sanitization.

## Scenario trace

| Scenario | Given, when and expected result | Test and source | Result |
|---|---|---|---|
| S73-1 | With telemetry enabled, Compose attaches Jaeger and Collector only to internal networks and publishes no ports directly | TestTelemetryTopology, deploy/local/telemetry_test.go:25 | Pass |
| S73-2 | Under OTLP export, internal peers can communicate and the agent and CI runner have no network shared with Jaeger | TestTelemetryTopology, deploy/local/telemetry_test.go:35 | Pass |
| S73-3 | Starting the optional stack forwards only the four specified loopback ports to their internal targets | TestTelemetryTopology, deploy/local/telemetry_test.go:45 and TestComposeKeepsJaegerQueryOnAnInternalNetwork, internal/api/agentruns_test.go:420 plus live Compose | Pass |

The isolated rv91 Compose run verified the four exact loopback bindings, a TCP connection on 4317, an OTLP POST on 4318, metrics on 8889 and Jaeger v3 services on 16686. Both telemetry namespaces lacked a default route and external DNS resolution. The temporary stack was removed.

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Tracking | Pass | main, one closing issue #73 on project 2, P08, ADR-0020, local-12, matching docs/specs/73-isolate-telemetry.md |
| 2 CI | Pass | All six checks below passed at the reviewed SHA |
| 3 Scope | Pass | Five changed files cover Compose topology, spec, platform notes and assertions |
| 4 Invariants | Pass | No change to contract, autonomy, workflow, budget, kill switch, verification command, agent permissions or AWS boundaries. The port test retains its exact binding assertion and also forbids direct publication |
| 5 Decisions | Pass | Existing ADR-0019 telemetry and ADR-0020 relay reused. Decision log regenerated with no diff |
| 6 Local suite | Pass | All four commands and live smoke passed |
| 7 Spec | Pass | All three scenarios traced above |
| 8 Hygiene | Pass | P08 and ADR-0020 commits. No credentials, binaries or changes to review rules or deployment access |

## CI at reviewed SHA
- [compose-demo](https://github.com/tmorais/software-factory/actions/runs/50103911415/job/154482534895) passed
- [go](https://github.com/tmorais/software-factory/actions/runs/50103911415/job/154482535372) passed
- [work-item](https://github.com/tmorais/software-factory/actions/runs/50103911457/job/154482533543) passed
- [agents](https://github.com/tmorais/software-factory/actions/runs/50103911415/job/154482534729) passed
- [images](https://github.com/tmorais/software-factory/actions/runs/50103911415/job/154482534195) passed
- [egress](https://github.com/tmorais/software-factory/actions/runs/50103911415/job/154482535042) passed
