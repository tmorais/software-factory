# Proof of work: PR #224 (closes #223)

| Field | Value |
|---|---|
| PR / issue | #224 / #223 (P09, ADR-0025, Step self-hosting) |
| Reviewed SHA | 527177d9dd78f35fc59f0ce2aa8d3e8e73ca4e03 |
| Merge base | 8835286a91a1b4ff5d95fc52b7eaf51f622d7ebe |
| Date (UTC) | 2026-12-22T03:17Z |
| Toolchain | go version go1.27.5 darwin/arm64; Python 3.15.3; Docker version 29.10.2, build 57d3ebd; Node v26.15.1 |
| Route | Ordinary: no Work Order, branch tmorais/console-kill-fresh-223, closes only #223; rehearsal API Work Order list empty |
| P13 memory | docs/diary/lessons.md (nightly brief stale): "Database skips revisited" and "Separate JSON counts" applied |

## Commands (run by the reviewer at the reviewed SHA)

Each log is trimmed to the last 300 lines plus every FAIL, SKIP or panic line. lint, unit, e2e and pg ran concurrently; none failed, none rerun.

| Command | Exit | Counts | Duration |
|---|---|---|---|
| make setup-agents | 0 | n/a | n/a |
| make lint ([log](lint.log)) | 0 | gofmt and go vet clean | 2s |
| make test ([log](unit.log)) | 0 | Python 197 passed; Go packages ok | 37s |
| go test -count=1 -json ./... | 0 | 844 pass, 0 fail, 42 database skips | n/a |
| make test-e2e ([log](e2e.log)) | 0 | 4 pass, 0 skip (separate -json run) | 12s |
| make test-pg on rv-pg-224, port 55224 ([log](pg.log)) | 0 | 112 PASS lines, 0 skip, 0 fail | 4s |
| make test-console ([log](console.log)) | 0 | 87 pass, 0 fail, 0 skip | 1s |

All 42 tests skipped without a database (30 pgstore, 11 pgaudit, 1 lander) appear by name as PASS in pg.log.

## Browser check

Built Console in headless Chromium (playwright-cli) against a stub /v1 on a free loopback port.

| Case | Observed |
|---|---|
| Flag flipped while open | Read "killed" at the next poll (30 s); focus stayed on the Temporal UI link |
| HTTP 500 refresh | Every flag "State unknown: could not be refreshed", one alert; the same alert node survived retries |
| Recovery | "active" again, alert gone, focus kept |
| Hung refresh, stream live and polling fallback | Reported as failed; recovered afterwards |
| Hung first load | "Could not load system" after 4.5 s, then recovered |
| Malformed rows | All shown as killed and unknown, none dropped |
| Navigation during a hung request | Fleet view not overwritten, focus kept, 0 system fetches in the next 36 s |

## Spec trace

| Scenario | Then | Test (console/test/kill-state-fresh.test.mjs) | Result |
|---|---|---|---|
| S223-1 | only killed:false without error reads active | line 29 | pass |
| S223-2 | bad view input reads killed with a reason | line 42 | pass |
| S223-3 | malformed rows kept | line 52 | pass |
| S223-4 | refetch after 30 s or "all" | line 61, source-text assertion; behaviour confirmed in browser | pass |
| S223-5 | only the live region is replaced, no re-announcement | line 70; browser focus check | pass |
| S223-6 | killed and unknown with one alert until success | lines 83,95 (second is a source-text assertion); browser check | pass |
| S223-7 | hung request aborted and reported | line 102 | pass |

## CI on the reviewed SHA

- go: SUCCESS https://github.com/tmorais/software-factory/actions/runs/50959624079/job/157318608718
- work-item: SUCCESS https://github.com/tmorais/software-factory/actions/runs/50959624058/job/157318608838
- compose-demo: SUCCESS https://github.com/tmorais/software-factory/actions/runs/50959624079/job/157318609062
- images: SUCCESS https://github.com/tmorais/software-factory/actions/runs/50959624079/job/157318609013
- egress: SUCCESS https://github.com/tmorais/software-factory/actions/runs/50959624079/job/157318609309
- agents: SUCCESS https://github.com/tmorais/software-factory/actions/runs/50959624079/job/157318609076

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base main; closes only #223; Pillar, ADR, Step and Spec set; no docs/proofs change by the implementer |
| 2 CI | pass | all checks above succeeded |
| 3 Scope | pass | console source, one new test file, one spec |
| 4 Invariants | pass | kill state decoding is stricter; no existing test changed; no Go, policy, workflow or dependency change |
| 5 Decision hygiene | pass | no new technology, no decision reversed |
| 6 Suite | pass | table above |
| 7 Spec match | pass | S223-1 to S223-7 traced; source-text assertions follow overview.test.mjs on main |
| 8 Hygiene | pass | no secrets or binaries; commit cites P09 ADR-0025 |

## Non-blocking limits

- Closing the view clears its timers and discards a late response; the in-flight request is not aborted and ends within 4.5 s.
- A /v1/system response slower than 4.5 s counts as failed. It never reads active. Server latency under a hung flagd was not established.
- By reading the code: an event stream that reopened more often than every 4.5 s while /v1/system hung would keep replacing the request and delay the failure notice. Not exercised.
