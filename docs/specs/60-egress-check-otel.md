# Spec 60: egress-check covers the otel profile (Jaeger, Collector)

| Field | Value |
|---|---|
| Issue | #60 |
| Pillar / ADR | P08 / ADR-0020 (telemetry: ADR-0019) |
| Status | Approved |

## Problem
`make egress-check` proves the allow-list for the `app` profile only. The `otel` profile (OTel Collector and Jaeger,
ADR-0019) is not checked, so a change that gives either container a route to the internet, or publishes a port on
all interfaces, would go unnoticed. ADR-0020 says every container that talks outside is confined to `internal: true`
networks; this spec makes the otel profile prove it.

## Scope
- **In:** an opt-in `otel` section in `scripts/egress-check.sh`, enabled by `EGRESS_CHECK_OTEL=1` after `make up-otel`.
- **Out:** changing `.github/workflows/` (guardrail, owner approval; see Open questions), changing the Compose
  networks (see Findings), the `obs` network itself (PR #57, issue #42).

## Contract
- `EGRESS_CHECK_OTEL=1 make egress-check` runs the existing checks plus the otel section; without it the section
  prints `otel profile: skipped (...)` and changes nothing else.
- Jaeger and the Collector images are scratch images without a shell, so the script probes them from a throwaway
  container that joins the target's network namespace (`docker run --network container:<id>`), reusing the built
  `software-factory/ci-runner:local` image (python, no secrets, no proxy variables). The probe sees the target's own
  interfaces, routes and DNS.
- The script exits non-zero if any check fails (existing `fail` flag).

## Scenarios

### S60-1: the otel section is opt-in
- **Given** the stack is up, with or without the otel profile
- **When** `make egress-check` runs without `EGRESS_CHECK_OTEL=1`
- **Then** it prints `otel profile: skipped (set EGRESS_CHECK_OTEL=1 after make up-otel ...)`, runs no otel check,
  and the result depends only on the app checks; with `EGRESS_CHECK_OTEL=1` it prints the `otel profile` section
- **Test level:** compose-demo (the script's own checks, run live)

### S60-2: Jaeger has no internet egress
**Original failure before #57 and #73:** Jaeger sits on the non-internal `default` network and has real internet egress. The fix
is tracked in #73. The check stays enabled and goes green when that lands.

- **Given** `make up-otel` is running
- **When** the probe runs in Jaeger's network namespace
- **Then** direct connects to 1.1.1.1:443, 93.184.216.34:80, 169.254.169.254:80 and host.docker.internal:11434 fail,
  and example.com, api.github.com and sts.us-east-1.amazonaws.com do not resolve
- **Test level:** compose-demo

### S60-3: the Collector has no internet egress
**Original failure before #57 and #73:** the Collector sits on `default` and has real internet egress. The fix is tracked in
#73. The check stays enabled and goes green when that lands.

- **Given** `make up-otel` is running
- **When** the probe runs in the Collector's network namespace
- **Then** the same connects fail and the same names do not resolve. ADR-0019 sends traces to Jaeger and metrics to a
  Prometheus scrape port; "nothing leaves the machine", so the Collector's allow-list is empty (it needs no proxy)
- **Test level:** compose-demo

### S60-4: Jaeger and Collector publish only on 127.0.0.1
- **Given** `make up-otel` is running
- **When** the published bindings of each container are inspected
- **Then** every binding (Jaeger 16686; Collector 4317, 4318, 8889) has host IP 127.0.0.1, through host-edge-otel (#73), and neither telemetry container publishes directly
- **Test level:** compose-demo

### S60-5: factoryd reaches the Jaeger query API over an internal network
**Original failure before #57 and #73:** the `obs` network and the `NO_PROXY` entry for Jaeger arrive with PR #57. The check
stays enabled and goes green when that merges.

- **Given** `make up-otel` is running
- **When** factoryd requests `http://jaeger:16686/api/v3/services` (Console v1 deep links, PR #57)
- **Then** it answers 200 directly (not through `egress-factoryd`)
- **Test level:** compose-demo

### S60-6: a failing check fails the script
- **Given** any otel check fails
- **When** the script finishes
- **Then** it prints `egress-check: FAILED` and exits non-zero
- **Test level:** compose-demo (observed live: S60-2, S60-3 and S60-5 fail on current `main`, exit 1)

## Findings (live run on `main` e4b6a58, 2026-12-13, `make up-otel`)
The new checks fail, correctly. Networks were not changed.
1. **Jaeger and the Collector have direct internet egress.** Both sit on `default` (not internal), so from their
   namespace 1.1.1.1:443 connects and example.com, api.github.com and sts.us-east-1.amazonaws.com resolve (example.com
   returned 104.20.23.154). 93.184.216.34:80 and 169.254.169.254:80 did not connect in this environment, and
   `host.docker.internal:11434` connected (a host port, reachable from `default`). This is gap (2) in
   `docs/blueprint/platform/01-local-profile.md`, "How step 12 works", now proven rather than only documented. The
   fix is a Compose network change (Jaeger on an internal `obs` network; the Collector on `obs` and `agent-net`,
   publishing through `host-edge`), which PR #57 starts for Jaeger. It needs an owner decision because the Collector
   publishes 4317, 4318 and 8889 and so cannot be internal-only.
2. **factoryd cannot reach Jaeger on `main`.** `jaeger` is not on a network factoryd shares, and it is missing from
   `NO_PROXY`, so wget goes through `egress-factoryd` and gets 403. S60-5 needs the `obs` network and the `NO_PROXY`
   entry from PR #57, and passes only after that merges.

## Non-functional
- Needs no secrets and no internet. The script never starts or stops containers; the probe container is `--rm`.
- Jaeger and Collector ports are read from `docker inspect`, so a new published port is covered automatically.
- Before PR #57 and a network fix land, `EGRESS_CHECK_OTEL=1` fails by design.

## Open questions
1. **CI.** Recommended follow-up: add `make up-otel` and `EGRESS_CHECK_OTEL=1` to the `egress` job in
   `.github/workflows/ci.yml` once the findings are fixed. That is a guardrail change and needs owner approval; this
   spec does not touch it.
