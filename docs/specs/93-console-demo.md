# Spec 93: Bounded local Console demo traffic

| Field | Value |
|---|---|
| Issue | #93 (Console v1, #36) |
| Pillar / ADR | P10 / ADR-0015, ADR-0023, ADR-0014 |
| Status | Implemented |

## Problem
Console v1 needs repeatable activity to demonstrate status changes. The example Work Orders have fixed IDs that
collide on the second run, and a demo that shares the developer's Postgres, Temporal task queue or ports would pollute
`/v1/stats`, could be picked up by a real-capable worker, and could reach a real destination.

## Scope
- **In:** `scripts/console-demo.sh` and three Make targets. The script owns a private stack (Postgres, Temporal,
  flagd, factoryd) for the demo, submits a finite set of orders and lets the operator decide waiting ones. Local
  profile only (ADR-0014).
- **Out:** real agent traces, real queue contention, any Console write path (the Console stays read-only), changes to
  Compose, `factoryd` or the shared stack.

## Contract
- **Private stack.** `make demo-console-start` creates three labelled containers (`sf.console-demo=1`, named
  `sf-console-demo-{postgres,temporal,flagd}`, `--rm`, published only on `127.0.0.1`) from images already used by
  Compose: Postgres database `factory_demo` on 15432, Temporal on 17233 (UI 18233), flagd on 18013 (same flag file,
  read-only). It builds `factoryd` and runs it in the foreground on `127.0.0.1:18080` under `env -i` (no inherited
  credentials) with `-agent=fake -ci=fake -risk=fake -lander=fake -policy=legacy -fake-ci-fail-first=1
  -store=postgres -audit=postgres` and explicit `-pg-dsn`, `-temporal`, `-flagd-*`, `-temporal-ui` flags. Adapters and
  endpoints are pinned on the command line, never read from the environment. None of the demo ports is a shared-stack
  port (5432, 7233, 8013, 8080, 8088, 8090-8092, 8233); `start` refuses if any demo port is already in use.
  Ctrl-C or SIGTERM stops the worker, deletes the three containers and the state dir. The demo database, Temporal
  history and orders are discarded with them, so `/v1/stats` and the shared Temporal never see demo data.
- **Own task queue by construction.** Temporal is private to the demo, so no worker of the shared stack can poll it.
- **Console.** `http://127.0.0.1:18080/console/` (served by the demo worker); Temporal UI on 18233.
- `make demo-console [N=2]` submits N orders (1..4) once and exits: the A3 dependency upgrade first, then the A2
  feature, alternating. Ids are the next unused `wo-<year>-98NNNN` (probed with `GET /v1/workorders/{id}`). Output
  labels each order SIMULATED.
- `make demo-console-decide ID=wo-YYYY-98NNNN VERDICT=approve|reject` posts one decision as `demo-operator`, only for
  demo-block ids in `awaiting-human`. Nothing approves automatically.
- **Strict destination.** `DEMO_API` (default `http://127.0.0.1:18080`) must match exactly
  `^http://(127.0.0.1|[::1]):<port>$`: no hostname (including `localhost`), userinfo, path, query, fragment or https;
  port 1-65535 and not a shared-stack port. `curl` runs with `--noproxy '*'` and never follows redirects.
- **Fail closed on unverified worker or stack.** Before every `submit` and `decide` the script refuses (exit 2) unless:
  no credential variable (`GITHUB_TOKEN GH_TOKEN GITHUB_APP_PRIVATE_KEY ANTHROPIC_API_KEY OPENAI_API_KEY
  AWS_ACCESS_KEY_ID AWS_SESSION_TOKEN AWS_PROFILE FACTORY_FRONTIER_API_KEY`) is set; the three demo containers are
  running, labelled and bound only to `127.0.0.1` (`docker inspect`); the pid recorded by `start` is alive and is the
  only listener on the API port; and the demo Temporal task queue has exactly one poller identity, that pid. Any
  check that cannot be completed (no docker, no pid file, unreadable output) refuses.
- `DEMO_API` and `DEMO_STATE_DIR` exist so tests can point at a fake API; every check above still applies.

## Scenarios

### S93-1: Recovery first
- **Given** a freshly started private stack (fake CI fails its first check run, once per worker)
- **When** the operator runs `make demo-console`
- **Then** the A3 dependency upgrade is submitted first, so the single configured CI failure produces one Auto-Fix and
  it lands; every submitted order is labelled SIMULATED.
- **Test level:** unit (script against a fake API); live run recorded in the PR (audit rows `checks.failed`,
  `autofix.pushed`, `checks.passed`, `workorder.landed` for `wo-2026-980001`)

### S93-2: Waiting is never answered unattended
- **Given** a demo A2 order that reached `awaiting-human`
- **When** the demo has submitted its orders
- **Then** it sends no decision; only `decide` on a demo-block id in `awaiting-human` sends one. Non-demo ids and
  orders in any other status are refused.
- **Test level:** unit; live run (`wo-2026-980002` waited, then landed after `decide approve`)

### S93-3: Unsafe destination or environment is refused
- **Given** a non-loopback, hostname, https, userinfo, path/query/trailing-slash, portless, out-of-range or
  shared-port `DEMO_API`, or a credential variable
- **When** the operator runs `submit` or `decide`
- **Then** it exits 2 with `refused` before any submission or decision.
- **Test level:** unit

### S93-4: Bounded repeat
- **Given** an earlier demo order in the same stack
- **When** the operator runs `make demo-console` again
- **Then** ids continue from the next free `98NNNN`, previous orders are untouched, and N outside 1..4 is refused
  without submitting.
- **Test level:** unit

### S93-5: Private database and Temporal
- **Given** the plan (`console-demo.sh plan`, which `start` also uses)
- **Then** Postgres is the dedicated `factory_demo` database on 15432, Temporal is 17233, the API is 18080, all on
  `127.0.0.1`, none a shared-stack port or the default DSN, and the adapters are pinned fake/postgres.
- **Test level:** unit; live run (demo audit rows only in `factory_demo`; shared Postgres and Temporal unchanged,
  all 12 shared containers still running after stop)

### S93-6: Unverified worker or stack is refused
- **Given** a stopped, unlabelled or non-loopback demo container, no recorded worker, a dead recorded pid, another
  process on the API port, no poller, a foreign poller, or two pollers
- **When** the operator runs `submit` or `decide`
- **Then** it exits 2 with `refused`; nothing is submitted or decided.
- **Test level:** unit (fake `docker` on PATH)

## Non-functional
- Bounded: at most 4 submissions per invocation, no loop. The one background child is the demo worker, owned by the
  foreground `start` and killed with it.
- No prompts, credentials or tool arguments are printed or sent. The Console stays read-only.
- The demo Postgres credential (`factory`/`factory`) is a throwaway on a loopback-only, `--rm` container (ADR-0014).
- Needs Docker, `jq`, `curl`, `lsof` and Go. Docker images are the ones Compose already pulls.
- Agent-run detail and queue contention are unavailable (fake adapters); traces need `make up-otel`.

## Open questions
None.
