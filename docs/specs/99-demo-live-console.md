# Spec 99: Live v1 Console for the isolated demo

| Field | Value |
|---|---|
| Issue | #99 (Console v1, #36; follows #93 and #92) |
| Pillar / ADR | P10 / ADR-0015, ADR-0023, ADR-0014 |
| Status | Implemented |

## Problem
The isolated demo (spec 93) serves only the v0 Console on 18080. The standalone v1 Console (live refresh, spec 92) on
8088 reads the shared factory, so demo orders never show up in it. The v1 Console must show demo traffic live
without redirecting the shared Console and without loosening its read-only proxy or network restrictions.

## Scope
- **In:** `scripts/console-demo.sh` (`start`, `plan`, new `caddyfile`), this spec and its tests.
- **Out:** `console/src`, the shipped `Caddyfile` and `console.Dockerfile`, Compose, `factoryd`, the shared Console
  on 8088 and any shared-stack port, any write path.

## Contract
- **Entry point.** `make demo-console-start` also builds the standalone Console image
  (`deploy/docker/console.Dockerfile`, tagged `sf-console-demo/console:local`, never the shared tag) and runs it as
  container `sf-console-demo-console`, labelled `sf.console-demo=1`, `--rm`, published only on
  `127.0.0.1:18088`, read-only root, `--cap-drop ALL`, `no-new-privileges`, pid and memory limits. v1 is
  `http://127.0.0.1:18088/`; v0 stays on 18080.
- **Same shipped proxy, demo upstream only.** The container uses the shipped `Caddyfile` with exactly one change:
  the upstream `factoryd:8080` becomes the demo worker `sf-console-demo-factoryd:18080`, resolved to the host
  gateway through `--add-host`. The `/v1` read-only policy (GET/HEAD only), SSE handling and static serving are
  unchanged. The script refuses to start if the upstream line is not found exactly once or the shared upstream is
  still present.
- **Startup errors.** `start` refuses if 18088 (or any demo port) is in use, before creating anything. After the
  container starts it probes `GET /v1/stats` through it for up to 30s; a Console that cannot reach the demo worker
  (for example no Docker host gateway) stops the demo with a message, and the exit trap removes everything.
- **Cleanup.** Ctrl-C or SIGTERM removes the Console container and its image tag with the rest of the stack. The
  shared Console, its fleet and ports are untouched.

## Scenarios

### S99-1: Loopback v1 entry point on a dedicated port
- **Given** the demo plan
- **When** `console-demo.sh plan` runs
- **Then** it lists a v1 Console on `127.0.0.1:18088`, which is not a shared-stack port, next to the v0 URL.
- **Test level:** unit

### S99-2: The demo Console proxies only to the demo worker
- **Given** the shipped Caddyfile
- **When** `console-demo.sh caddyfile` runs
- **Then** the output equals the shipped file with only the upstream replaced by `sf-console-demo-factoryd:18080`;
  `factoryd:8080` does not appear and the read-only `/v1` policy lines are unchanged.
- **Test level:** unit

### S99-3: A busy Console port is a startup error
- **Given** something already listens on 127.0.0.1:18088
- **When** `console-demo.sh start` runs
- **Then** it exits non-zero naming the port, before any container is created.
- **Test level:** unit

### S99-4: New demo orders appear without refresh, shared fleet unchanged
- **Given** the demo is running and the v1 Console tab is open on 18088
- **When** two demo orders are submitted, then the demo is stopped
- **Then** both rows appear without a page reload (one landed after Auto-Fix, one `awaiting-human`), a write through
  the Console is refused (405), the shared fleet on 8088 is identical before and after, and no demo container,
  state dir, image tag or listener remains.
- **Test level:** live run recorded in the PR (browser tab on 18088, audit `autofix.pushed` for `wo-2026-980001`)

### S99-5: SSE reconnect
- **Given** the open v1 tab
- **When** the Console container restarts
- **Then** the status shows reconnecting and stale, then Live again without a reload.
- **Test level:** live run recorded in the PR

## Non-functional
- No model calls: the demo worker uses fake adapters; no inference, cloud or local, is involved.
- The build needs Docker and uses the same pinned images as CI's Console build.

## Open questions
None.
