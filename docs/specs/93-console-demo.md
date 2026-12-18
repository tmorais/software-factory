# Spec 93: Bounded local Console demo traffic

| Field | Value |
|---|---|
| Issue | #93 (Console v1, #36) |
| Pillar / ADR | P10 / ADR-0015, ADR-0023, ADR-0014 |
| Status | Implemented |

## Problem
Console v1 needs repeatable activity to demonstrate status changes, but the example Work Orders have fixed IDs that
collide on the second run, and nothing stops a demo from reaching a real agent, real credentials or a non-local API.

## Scope
- **In:** `scripts/console-demo.sh` and three Make targets that start a pinned simulated worker, submit a fixed
  finite set of orders, and let the operator decide waiting orders. Local profile only (ADR-0014).
- **Out:** real agent traces, real queue contention, a dedicated demo database, excluding demo orders from
  `/v1/stats` aggregates, any Console write path (the Console stays read-only), Compose changes.

## Contract
- `make demo-console-start` runs `factoryd` in the foreground with `-agent=fake -ci=fake -risk=fake -lander=fake
  -fake-ci-fail-first=1 -store=postgres -audit=postgres`, bound to `127.0.0.1:8080`, under `env -i` (no inherited
  credentials). Adapters are pinned on the command line, never read from the environment. Ctrl-C stops it.
- `make demo-console [N=2]` submits N orders (1..4) once and exits. Templates alternate: the A3 dependency upgrade
  first, then the A2 feature. Each gets the next unused id `wo-<year>-98NNNN` (probed with `GET /v1/workorders/{id}`
  until 404). Output labels each order SIMULATED and prints stop and retention instructions.
- `make demo-console-decide ID=wo-YYYY-98NNNN VERDICT=approve|reject` posts one decision as `demo-operator`. It
  accepts only demo-block ids whose status is `awaiting-human`. Nothing approves automatically.
- Preflight (`check`, and before every `start`, `submit` and `decide`) refuses with exit 2 when: the API is not
  plain-http loopback; any of `GITHUB_TOKEN GH_TOKEN GITHUB_APP_PRIVATE_KEY ANTHROPIC_API_KEY OPENAI_API_KEY
  AWS_ACCESS_KEY_ID AWS_SESSION_TOKEN AWS_PROFILE FACTORY_FRONTIER_API_KEY` is set; or anything listens on loopback
  8090, 8091 or 8092 (the `make up-app` agent, ci-runner and frontier), because such a worker could take demo orders
  from the shared Temporal task queue.
- `DEMO_API` and `DEMO_GUARD_PORTS` exist so tests can point at a fake API; the loopback rule applies to `DEMO_API`.

## Scenarios

### S93-1: Recovery first
- **Given** a freshly started pinned worker (fake CI fails its first check run, process-wide)
- **When** the operator runs `make demo-console`
- **Then** the A3 dependency upgrade is submitted first, so the single configured CI failure produces one Auto-Fix
  in its audit and it lands; every submitted order is labelled SIMULATED.
- **Test level:** unit (script against a fake API) and compose-demo for the Auto-Fix audit row

### S93-2: Waiting is never answered unattended
- **Given** a demo A2 order that reached `awaiting-human`
- **When** the demo has submitted its orders
- **Then** it sends no decision; only `decide` on a demo-block id in `awaiting-human` sends one. Non-demo ids and
  orders in any other status are refused.
- **Test level:** unit and compose-demo

### S93-3: Unsafe environment is refused
- **Given** a non-loopback or https API, a credential variable, or a listener on 8090/8091/8092
- **When** the operator runs `start`, `submit` or `decide`
- **Then** it exits 2 with `refused` before any submission or decision.
- **Test level:** unit

### S93-4: Bounded repeat
- **Given** an earlier completed or interrupted demo
- **When** the operator runs `make demo-console` again
- **Then** ids continue from the next free `98NNNN`, previous orders and audit rows are untouched, N outside 1..4 is
  refused without submitting, and output says orders and audit stay (audit is append-only).
- **Test level:** unit

## Non-functional
- Bounded: at most 4 submissions per invocation, no loop, no background process. The demo id block holds 9,999 ids.
- No prompts, credentials or tool arguments are printed or sent. The Console stays read-only.
- Fake CI counts failures per process, so Auto-Fix appears only on a freshly started worker; the script says so.
- Known limits, not solved here: demo orders share the Compose Postgres and are distinguishable only by the 98NNNN
  id block, so `/v1/stats` includes them. Agent-run detail and queue contention are unavailable (fake adapters);
  traces need `make up-otel`.

## Open questions
None blocking. Follow-up candidates: a dedicated demo database and a stats exclusion marker.
