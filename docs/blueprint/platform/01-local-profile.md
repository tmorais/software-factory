# Local Profile — the full factory loop on Docker, AWS optional

**Version:** 0.1 · **Owner:** Director Factory Platform · **Status:** Proposed
**Related:** ADR-0014 (decision), `00-build-stack.md` (`aws` profile)

## Goal
Run one real Work Order end to end on a laptop: a Strands agent edits a real GitHub repo, checks run, the risk
gate and policy decide, and the factory queue merges. No AWS account, no AWS credentials.

## Target topology

```
host (macOS / Linux)
├── ollama (native, optional: Metal/CUDA GPU)            :11434
└── docker compose (deploy/local)
    ├── temporal (dev server, named SQLite volume)      :7233  UI :8233
    ├── flagd    (deploy/flags/*.json, hot reload)       :8013
    ├── postgres (Work Order store, audit)                 127.0.0.1:5432
    ├── otel-collector → jaeger (optional, make up-otel)  127.0.0.1:4317  UI 127.0.0.1:16686
    ├── factoryd (Factory API + worker + /console)       127.0.0.1:8080
    ├── agent-upgrader (Strands, HTTP entrypoint)        :8090   → workspace volume, egress: github.com + model
    └── ci-runner (verification_command, no secrets)     internal `ci` network only, citree volume
external: github.com (repo, checks, merge), api.anthropic.com (if provider=anthropic)
```

## What exists today
| Piece | State |
|---|---|
| Temporal dev server + flagd + Postgres in Compose | Works (`make up`) |
| Work Order store | In-memory by default; Postgres with `-store=postgres` (on in `make up-app`), survives factoryd restarts |
| Audit sink | Logging fake by default; append-only, hash-chained Postgres table with `-audit=postgres` (on in `make up-app`), `make audit-verify` |
| Factory API + playbook worker | Hybrid agent by default, explicit `FACTORY_AGENT=fake` for demos. Run on the host (`make run`) or in a container (`make up-app`). Every port has a real local adapter behind a flag (below) |
| Agent container (`deploy/docker/agent.Dockerfile`) | Stdlib HTTP runtime on the AgentCore contract (`/ping`, `/invocations`), host :8090; verified against host Ollama |
| Kill switch (fail-closed) | Works against local flagd |
| Model provider config (`anthropic` / `ollama`, fail-closed) | Done, `agents/src/factory_agents/kit/models.py` |
| `deploy/local/.env` | Interpolated by Compose into explicit per-service env allowlists (no `env_file`): factoryd gets GitHub vars and no model keys; the agent gets model vars and no GitHub credential; ci-runner gets nothing |
| Risk scorer | Fake by default; deterministic rules over the GitHub diff with `-risk=rules` / `FACTORY_RISK=rules` (needs hybrid or `-agent=http`) |
| Policy gate | Go green-lane rule by default (`-policy=legacy`); Cedar policies in `policies/` evaluated in process with `-policy=cedar` / `FACTORY_POLICY=cedar` |
| Merge | Fake by default; serial per-repo queue that squash-merges on GitHub with `-lander=github` / `FACTORY_LANDER=github` (needs hybrid or `-agent=http`, `-ci=container` and `-risk=rules`) |
| Agent runner | [Hybrid by default](../decisions/ADR-0026-hybrid-routing.md). Single provider with `-agent=http` / `FACTORY_AGENT=http` |
| CI | Fake by default; exact-SHA checkout + `ci-runner` + GitHub check runs with `-ci=container` / `FACTORY_CI=container` |
| GitHub identity | GitHub App installation tokens when `GITHUB_APP_*` is set (overlay `docker-compose.github-app.yml`); `GITHUB_TOKEN` fallback |
| Telemetry | Off by default; traces and metrics to the OTel Collector → Jaeger with `make up-otel` (ADR-0019) |
| Live end to end | All real adapters landed tmorais/factory-sandbox#3 on 2026-12-11 (see Live end-to-end run) |

## Work to reach a first real local run
In order. Each step should be demoable on its own.

| # | Item | Port | Notes | Size |
|---|---|---|---|---|
| 1 | ✅ Dockerfile for `factoryd`; add to Compose | — | Also removes "Go on the host" as a prerequisite. `env_file` was later replaced by explicit per-service env allowlists (ADR-0014 rule 3) | S |
| 2 | ✅ HTTP entrypoint for the agent (same payload as `app.py`: `work_order`, `task`, `workspace`) + Dockerfile, `pip install .[local]` | Agent | `app.py` stays the AgentCore entrypoint for `aws` | S |
| 3 | ✅ `RunAgent` HTTP adapter in Go (`internal/agenthttp`, `factoryd -agent=http`): clone repo into a per-run workspace volume, POST to the agent, push branch, open PR | Agent | Needs GitHub credentials (item 4) | M |
| 4 | ✅ GitHub App for the factory (`forge.AppTokenSource`; `GITHUB_TOKEN` stays the fallback); secrets in `.env` and `deploy/local/secrets/`. Live run 2026-12-11 | Identity | One App, not per agent, in `local`. See How step 4 works | S |
| 5 | ✅ CI adapter (`internal/cicontainer`, `factoryd -ci=container`): run `verification_command` in a container on the PR head; also read GitHub check runs when the repo has Actions | CI | The command is fixed by the Work Order; agents cannot change it (invariant 7) | M |
| 6 | ✅ Factory serial queue `Lander` (`internal/lander`, `factoryd -lander=github`): per-repo slot → update branch → re-verify a changed head → squash-merge pinned to the SHA | Lander | Emits queue-wait and land-time metrics for ADR-0004 (audit event + slog; OTel in step 11). Live run 2026-12-11 (see How step 6 works) | M |
| 7 | ✅ Postgres Work Order store (`internal/workorder/pgstore`, `factoryd -store=postgres`, ADR-0016) | Store | Same `workorder.Store` interface; one contract suite for memory and Postgres | S |
| 8 | ✅ Audit sink: append-only, hash-chained Postgres table (`internal/audit/pgaudit`, `factoryd -audit=postgres`, `make audit-verify`) | Audit | Same audit event schema as `aws` | S |
| 9 | ✅ Cedar evaluator in-process (Cedar Go library) for the policy gate (`policies/*.cedar`, `internal/policy/cedar`, `factoryd -policy=cedar`, ADR-0018) | Policy | Same policy files as `aws`. Live run 2026-12-11 (see How step 9 works) | M |
| 10 | ✅ Rules-only risk scorer (`internal/risk/rules`, `factoryd -risk=rules`): diff size, sensitive and forbidden paths, test deltas | Risk | Replaces `-fake-risk` (fake stays default). Live run 2026-12-11 (see How step 10 works) | S |
| 11 | ✅ OTel Collector + Jaeger in Compose (`make up-otel`, profile `otel`); GenAI semconv from Strands; factoryd traces and metrics (ADR-0019) | Telemetry | Opt-in by `OTEL_EXPORTER_OTLP_ENDPOINT`; off by default. See How step 11 works | S |
| 12 | ✅ Container hardening for agent and CI containers: non-root (`USER 10001`), read-only root fs (now Jaeger too), `cap_drop: ALL`, `no-new-privileges`, no Docker socket; every egressing container on `internal: true` networks, exits only via Squid allow-lists (`egress-agent`: model endpoint; `egress-factoryd`: GitHub), `host-edge` publishes loopback ports, `make egress-check` + CI `egress` job. See How step 12 works | Isolation | Plain Docker, trusted repos only (ADR-0014) | S |
| 13 | ✅ CI fitness function for ADR-0014: no AWS credentials, `*.amazonaws.com` sinkholed on the runner, Go import guard (`internal/archtest`, transitive) and Python import guard (`agents/tests/test_aws_imports.py`), `compose-demo` job (fakes, no secrets → `landed` → `audit-verify`), on top of lint, Go, Postgres, e2e, agent and image checks. See How step 13 works | — | ADR-0014 fitness function | S |
| 14 | ✅ Factory Console (ADR-0015, ADR-0023, P10-D06). Standalone dashboard with Fleet, Work Order timeline, agent runs, Queue, System, live SSE and shareable links. Prometheus scrapes factoryd at `/metrics`. | Read model | Read-only, loopback only, no prompts in responses | L |

## Prerequisites on the machine
- Docker (Docker Desktop, OrbStack or Colima).
- For `FACTORY_MODEL_PROVIDER=ollama`: Ollama installed natively (GPU access is poor from inside Docker on macOS)
  and the model pulled: `make ollama-pull` (default `qwen3.8:27b`, ~17 GB). Larger coder models land more changes;
  set `FACTORY_MODEL_ID` in `deploy/local/.env` if the machine has the RAM.
  The agent sends Ollama `num_ctx` from `FACTORY_MODEL_CONTEXT_TOKENS` (default 16384, prompt plus answer); it must be
  larger than `FACTORY_MODEL_MAX_TOKENS` (default 8192). A larger context needs more memory (spec 243).
- For `FACTORY_MODEL_PROVIDER=anthropic`: `ANTHROPIC_API_KEY` in `deploy/local/.env`.
- A GitHub repo the factory may change, plus the App or token from item 4. Use a sandbox repo first.
- Only for host development (`make run`, `make test`): Go 1.26+ and Python 3.12+. The Compose stack needs neither.

## How step 3 works
- `factoryd -agent=http` (`FACTORY_AGENT=http`) swaps the fake agent for `internal/agenthttp.Runner`. The default hybrid route adds planning, isolated verification and review before push.
- Per attempt: fresh work tree at `/workspace/<id>` from `target.base_branch`, agent called with the task built from
  `plan.units` (the v0 contract has no task field), then commit, force-push `factory/<id>` (`shadow/<id>` for A0), and
  find-or-open the PR. Retries reuse the branch and the PR.
- Trust boundary: git metadata lives in the `gitdata` volume (factoryd only). The agent's tree has no `.git`; hooks and
  fsmonitor are disabled; the token goes per command as an HTTP header, never into a URL or git config.
- The agent container gets an explicit env allowlist (no `GITHUB_TOKEN`); factoryd gets no model keys.
- Agent isolation (spec 298): the agent's Anthropic calls go through `model-gateway`, which holds `ANTHROPIC_API_KEY`
  and serves `POST /v1/messages` only. `POST /invocations` on the agent and frontier needs the stack's token: `make`
  creates it in `deploy/local/.agent-token`, gives factoryd the token and the services its SHA-256. A stack or agent
  started without `make` refuses every invocation until `FACTORY_AGENT_TOKEN` and `FACTORY_AGENT_TOKEN_SHA256` are
  set. Verification commands inherit only `PATH`, `HOME`, `LANG` and the toolchain variables. The self-hosting overlay
  publishes no Temporal port. Check with `make test-agent-isolation`.
- The gateway serves only a caller that presents the stack's agent token, and the implementer stops its own loop at
  the order's cap and at fixed turn, failed-verify and time limits (specs 298 and 159).
- Risk (unless `-risk=rules`), merge and CI (unless `-ci=container`) are still fakes: the workflow reports `landed` while the real PR stays open until steps 5–6.
- Known gaps: verification commands that call git find no repo (neither the agent's tree nor the CI tree has `.git`); the diff is not checked against
  `forbidden_paths` before push (Cedar gate, step 9); tokens spent in a failed attempt are not charged to the budget; factoryd pushes every file the agent leaves, so a
  verify step that dumps the environment (holding `ANTHROPIC_API_KEY` with provider=anthropic) would be committed. Keep
  sandbox verification commands trivial until a pre-push file/secret check lands with the step-9 gate.

## How step 5 works
- `factoryd -ci=container` (`FACTORY_CI=container`, requires `-agent=http`) swaps the fake CI for `internal/cicontainer`.
- Per check: fetch exactly the head SHA into a fresh tree on the `citree` volume (not the agent's workspace), then the
  `ci-runner` container runs the Work Order's `verification_command` there with `Workspace.verify`, the same code as the
  agent's tool (shlex, no shell). A failing command is a result (`passed=false`, output tail in `ChecksResult.Details`,
  which Auto-Fix passes to the agent); a timeout is a failure; a binary missing from the image is a non-retryable error.
- If the repo has active GitHub Actions workflows, the SHA must also pass its check runs (success/neutral/skipped).
  Fail closed: if no run appears within the grace period (default 2 min), the check errors (`ChecksNotTriggered`)
  instead of passing an unverified SHA. Repos whose workflows skip pushes via path filters need an opt-out (not built).
  The wait ends only when every workflow run of this repository for the head has completed (spec 230, S230-8).
  If local verify already failed, GitHub is read once, not waited on. Repos with no active workflows skip this.
- Verify runs in its own process group; everything it started is killed when it returns or times out, and
  `init: true` reaps orphans in the long-lived containers.
- `ci-runner` has no secrets, no strands or model SDKs, and sits on an `internal: true` network reachable only from
  factoryd: no egress, no route to the agent.
- Live run (2026-12-11, tmorais/factory-sandbox#2, gemma4): first commit dropped the trailing newline → local
  `make verify` failed and the sandbox's Actions `verify` run failed on the same SHA → Auto-Fix with the output tail →
  second commit passed both → green lane. Fetch-by-SHA from github.com and check-run polling worked with a classic
  `repo`-scope token.
- Gaps: verify commands that download dependencies fail until the step-12 egress allow-list; commit statuses
  (non-Actions CI) are not read; the token needs Actions read for repos with workflows (GitHub docs), and whatever
  the check-runs endpoint requires (not documented for fine-grained tokens; a 403 names it from `X-Accepted-GitHub-Permissions`).
- **Self-hosting verify (spec 62, #49 exit row 3).** This repo's verification command is `make verify`: lint, `go test
  -count=1 ./...` and the agents pytest suite; never e2e, Postgres or Docker. It needs no network and no `.git`. The
  `ci-runner-selfhost` image target (`deploy/docker/agent.Dockerfile`, about 1.3 GB) is `ci-runner` plus Go 1.26.12, the
  Go module cache pre-fetched from `go.mod`/`go.sum` (`GOPROXY=off`, `GOTOOLCHAIN=local`) and the agents test
  dependencies; base images are pinned by digest. Select it with `FACTORY_CI_RUNNER_TARGET=ci-runner-selfhost
  FACTORY_CI_RUNNER_IMAGE=software-factory/ci-runner-selfhost:local make up-app`. A change to `go.mod`, `go.sum` or
  `agents/pyproject.toml` needs an image rebuild, or `make verify` fails offline (fail closed). The default `ci-runner`
  keeps `/tmp` noexec (step 12); `go test` needs an executable directory, so the Makefile layers
  `deploy/local/docker-compose.selfhost.yml` only when that target is selected, adding an exec tmpfs at `/gotmp`
  (`GOTMPDIR=/gotmp` in the image). The root filesystem stays read-only.
  `make test-verify-image` builds the image and runs `make verify` in it with `--network none --read-only --cap-drop
  ALL`, from a tree with no `.git`, twice.
- **Self-hosting agent (spec 230).** The agent's `verify` tool runs the same command in its own container, so the same
  overlay also builds `agent-upgrader` from the `agent-selfhost` target (`ci-runner-selfhost` with the agent's
  entrypoint), tags it `software-factory/agent-upgrader-selfhost:local` and adds the `/gotmp` tmpfs. Networks, proxy
  and environment do not change, and the default profile keeps the plain `agent` image. `make test-verify-agent-image`
  runs verify in it as compose runs the service, with no network. CI job `agent-image` runs it on pushes to `main` only (not a required check).

## How step 6 works
- `factoryd -lander=github` (`FACTORY_LANDER=github`, requires `-agent=http`, `-ci=container` and `-risk=rules`) swaps the fake for `internal/lander`. The
  workflow still checks the kill switch and the gate before `Land`; the Lander adds its own kill check right before the
  merge, because queueing and re-verification can take minutes (fail closed; a hit fails the land, it does not halt).
- **One PR at a time per repo.** The slot is a Postgres session-level advisory lock keyed by repo (lowercased) when
  `-store=postgres` (the `make up-app` default), held on a dedicated connection for the whole land. A crashed worker
  drops its connection and Postgres frees the slot, with no lease or heartbeat-expiry to get wrong; it also holds across
  several factoryd. Without Postgres, an in-process mutex per repo (single worker only). Why not a Temporal per-repo
  queue workflow: it needs signal plumbing and lease recovery for a guarantee Postgres gives for free here, and the
  workflow stays free of new nondeterminism. Waiting polls `pg_try_advisory_lock`, so heartbeats and cancellation keep
  working; wait is capped at 30 min (ADR-0004 p90) and then retried once. Order is not FIFO (known gap; ADR-0004 priority
  classes would hook in here).
- **Steps** (each repeated up to 3 rounds if the base moves under us): get the PR (closed, already merged or head not the
  verified SHA → non-retryable) → compare says the head is behind base? → `PUT /pulls/{n}/update-branch` with
  `expected_head_sha` (202, async: poll until the head moves) → **the head changed, so the verified SHA changed: the
  Lander calls the CI port on the new SHA** (container CI = exact-SHA checkout, `verification_command`, Actions check
  runs) and never merges unless it passes → kill check → `PUT /pulls/{n}/merge` with `merge_method=squash` and
  `sha=<verified head>`. Update-branch is always done when behind, whether or not the repo requires up-to-date branches.
- **Merge responses:** 405 naming a status check = required checks still pending (polled up to 20 min; red check runs
  end it early); other 405 = base protection (review, signed commits, ...), non-retryable; 405/422 mentioning a conflict
  or update-branch 422 conflict = `MergeConflict`, needs a human; 409 "Head branch was modified" = `HeadMoved`; 409
  "Base branch was modified" = update and re-verify again. A PR already merged at the verified head (lost response on
  retry) returns that merge SHA; merged at another head, or closed, fails with `MergedExternally` / `PRClosed`.
- **Failures leave the PR open** for a human and fail the Work Order (`landing failed: ...`). Error types: `MergeConflict`,
  `ChecksRedAfterUpdate`, `ChecksRed`, `ChecksTimeout`, `BaseProtection`, `HeadMoved`, `PRClosed`, `MergedExternally`,
  `KillSwitch`, `QueueContention`, `NoVerifier`.
- **Queue metrics (ADR-0004):** `LandResult` carries `slot_wait_ms`, `land_ms`, `branch_updated`, `rebases`; the workflow
  records them in a `land.completed` audit event (behind `workflow.GetVersion("land-metrics")`) and the Lander logs one
  `land` slog line per call (also on failure, with `outcome`). `Lander.Observe` is the hook step 11 uses for the OTel
  histograms. The `Land` activity gets its own 90 min StartToClose (queue wait + CI re-run), heartbeating every 20 s.
- Known gaps: red checks after update-branch fail the Work Order instead of looping back to Auto-Fix; the risk score and
  gate decision are for the pre-update SHA (the update only adds base commits; a diff-level re-gate is not built);
  a Land retried after update-branch already moved the head fails closed (`HeadMoved`); the re-check runs in container CI,
  which the real lander requires (spec 269); squash commit title is `<work order id> (#<pr>)`.
- Live run (2026-12-11, tmorais/factory-sandbox#3, qwen3.8:27b, all real adapters): green lane → slot wait 28 ms, land 3.8 s, no
  update-branch, squash-merged by the App as `9a8a77d`; `land.completed` and `workorder.landed` in the audit chain.
  See "Live end-to-end run" below.

## How step 4 works
- **Config (factoryd only).** `GITHUB_APP_ID`, `GITHUB_APP_INSTALLATION_ID`, `GITHUB_APP_PRIVATE_KEY_FILE`. If any is
  set, all three are required (partial config fails startup instead of silently using a token) and the App wins over
  `GITHUB_TOKEN`. Neither set keeps the old behaviour and errors. Selection lives in `cmd/factoryd/github_auth.go`; the
  startup checks for `-agent=http`, `-ci=container` and `-risk=rules` now accept either credential, and the log line
  names which one is in use (`github_auth=github-app|token`), never a value.
- **Mechanics (`internal/forge/auth.go`, stdlib only).** `TokenSource` is the one seam. `StaticToken` wraps the PAT;
  `AppTokenSource` signs an RS256 JWT (`iat` = now-60s, `exp` = now+9min, `iss` = App id; PKCS#1 or PKCS#8 PEM),
  POSTs `/app/installations/{id}/access_tokens`, caches the installation token and refreshes it 5 minutes before
  `expires_at`, under a mutex so concurrent activities share one exchange. `forge.GitHub`, `forge.Git`,
  `agenthttp.Runner` and `cicontainer.CI` hold a `TokenSource` and resolve it per API call and per git command; the
  token is never stored. 4xx from the exchange is non-retryable in Temporal; 5xx and network errors retry.
- **git.** Unchanged and already right for installation tokens: `http.extraheader` with `x-access-token:<token>` basic
  auth in the per-command `GIT_CONFIG_*` env, never in a URL, config file or the work tree.
- **Key handling.** Compose: put the key at `deploy/local/secrets/github-app.pem` (git-ignored). When it exists the
  Makefile layers `deploy/local/docker-compose.github-app.yml`, a Compose `secrets:` entry mounted read-only at
  `/run/secrets/github-app.pem` in `factoryd` only and sets `GITHUB_APP_PRIVATE_KEY_FILE` for it. The agent and
  ci-runner get no GitHub credential of any kind (trust boundary unchanged). Host `make run`: point
  `GITHUB_APP_PRIVATE_KEY_FILE` at the file. Parse errors never echo key material.
- **App permissions needed:** Contents, Pull requests (read/write), Checks (read/write), Actions (read), Metadata (read).
- **Authorship.** Commits keep the `software-factory` author and committer set by `forge.Git`; PRs opened with an
  installation token show the App (`<app-slug>[bot]`) as the PR author. Installation tokens expire after 1 hour.
- Validation: JWT header/claims/signature verified against the public key; token exchange, cache, refresh margin and
  concurrent single-flight against an `httptest` server; `GitHub` client picks up the refreshed token per call;
  selection (neither, token, App, App over token, partial, missing file) in `cmd/factoryd`.
- Live run (2026-12-11, tmorais/factory-sandbox#3): App auth for clone/push, PR, check runs, compare and merge; the PR author and the
  merger is `app/tmorais-software-factory`. A malformed `GITHUB_APP_ID` fails factoryd at startup (fail closed, value
  not echoed).
- Gaps: one installation per factoryd (no multi-repo routing); no key rotation without restart.

## How step 7 works
- `factoryd -store=postgres` (`FACTORY_STORE=postgres`, DSN in `FACTORY_PG_DSN`) swaps the in-memory store for
  `internal/workorder/pgstore` (pgx v5, ADR-0016). Memory stays the default for `make run` and tests; `make up-app`
  turns Postgres on. If Postgres is unreachable at startup factoryd exits; it never falls back to memory.
- One table, `work_orders` (`id` primary key, Work Order as `jsonb`, `status`, `run_id`, `updated_at`). Embedded SQL
  migrations run at every start in one transaction under `pg_advisory_xact_lock`, recorded in `schema_migrations`, so
  API and worker processes can start together.
- Same semantics as the memory store, held by one contract suite (`internal/workorder/storetest`) that both run:
  `Create` is `INSERT … ON CONFLICT DO NOTHING` (no row → `ErrConflict`, existing record untouched); `SetStatus` on a
  missing ID → `ErrNotFound`, an empty run ID keeps the previous one; timestamps are UTC, microsecond precision.
  `make test-pg` runs the Postgres variant against `PG_DSN` (default: the Compose database); CI runs it on a service
  container and fails if it skips.
- Trust boundary: `postgres` sits on its own `store` network that only factoryd joins (the agent and ci-runner cannot
  resolve it), and its host port binds to `127.0.0.1` (`FACTORY_PG_PORT`, default 5432). The `factory`/`factory`
  password is local-only. Data lives in the `pgdata` volume, which `make down` keeps: re-running `make demo-create`
  after a restart returns 409 for the same ID. `make store-reset` truncates the table.
- `make demo-store` prints the rows. Smoke (2026-12-11): `make up-app` → `demo-create` → workflow `landed` → row in
  Postgres → `docker compose restart factoryd` → `demo-get` returns the same record and live run; a second
  `demo-create` → 409. After a full `make down`/`up-app` the record was still there (Temporal's run state was not).
- Step 7 follow-up (#63, spec 49 row 4): the local Temporal dev server now stores SQLite history in
  `temporaldata`, separate from Postgres. Finish existing in-memory runs before upgrading. Keep the same
  Compose project and volumes across `make down` and `make up`. Removing the volume loses pending runs.
  This protects against container replacement, not disk loss. Run `make test-temporal-restart` with Docker
  Compose 2.24.4+ to exercise recovery in a disposable project.
- Other notes: `List` added for the Console (step 14, migration `0002_list_index.sql`); forward-only migrations; no TLS (loopback only).

## How step 8 works
- `factoryd -audit=postgres` (`FACTORY_AUDIT=postgres`, same `FACTORY_PG_DSN` as the store) swaps the logging fake for
  `internal/audit/pgaudit` (pgx, ADR-0016). The fake stays the default for `make run` and tests; `make up-app` turns
  Postgres on. If Postgres is unreachable at startup factoryd exits; it never falls back to the fake.
- One table, `audit_events`, with its own embedded migrations (`audit_schema_migrations`, own advisory lock). Each row:
  `seq` (1, 2, …, no gaps), `event` = the `playbook.AuditEvent` JSON with `at` in UTC, stored as `text` so the hashed
  bytes survive, `event_id` = hex(sha256(event)), `prev_hash` = previous row's hash (64 zeros for seq 1) and
  `hash` = hex(sha256(prev_hash ‖ event)). Work Order ID, type and SHA are generated columns for queries.
  Recompute in psql: `encode(sha256(convert_to(prev_hash || event, 'UTF8')), 'hex')`.
- **One global chain**, not one per Work Order: a single head to anchor, and dropping every event of one Work Order
  still breaks the chain. Cost: appends are serialized (one advisory lock), fine at local volume.
- Appends run at READ COMMITTED under `pg_advisory_xact_lock`: read tail, insert `seq+1`. Concurrent workers each
  link to the committed tail (tested with four pools).
- **Idempotent.** The workflow retries `EmitAudit` without limit, so a lost ack re-sends the same event. `event_id` is
  the dedupe key: the same event already stored is a no-op, even after later events were appended. Retries carry the
  same `workflow.Now` timestamp; distinct audits differ in type, SHA, attrs or time.
- **Append-only in the database.** Row triggers refuse `UPDATE`/`DELETE`, a statement trigger refuses `TRUNCATE`, both
  `ENABLE ALWAYS` so `session_replication_role = replica` does not skip them. (`REVOKE` would do nothing here: the
  Compose `factory` role owns the table.) `make store-reset` leaves the audit table alone, so the chain grows across
  demo reruns.
- **Verify.** `make audit-verify` (`cmd/auditverify`, honours `PG_DSN`) walks the chain by `seq` and checks for each row:
  contiguous `seq`, `prev_hash` = previous hash, hash recomputes, `event_id` recomputes. It prints the head (seq, hash)
  or the first broken seq and why, exiting 1. Tests disable the triggers (as the owner could) and edit an event, edit a
  hash, rewrite a whole row consistently, delete a middle row and append a forged row; each names the exact seq.
- Schema: the stored document is exactly `AuditEvent` (`work_order_id`, `type`, `sha`, `at`, `attrs`), the same event the
  `aws` sink (Firehose → S3 Object Lock) will receive.
- Trust boundary: same `store` network as step 7 (factoryd only; the agent and ci-runner cannot reach Postgres).
- Smoke (containerized, fakes): `make up-app`, `make demo-create` → `landed`; `make demo-audit` showed the 8-event chain
  for `wo-2026-000123` (started → agent → checks.failed → autofix → checks.passed → risk → green lane → landed), every
  `hash_ok` true; `make audit-verify` → `audit chain OK: 8 events`; `DELETE FROM audit_events` → refused.
- Gaps: the table owner can still `DISABLE TRIGGER`, rewrite every hash from a point on, or truncate the tail and
  drop the table; Verify catches edits but not a consistent rewrite of the tail without an external anchor of the head
  hash (aws: S3 Object Lock). No retention. P09-D02 fields `evidence_hashes`, `decision`, `trace_id` are not in
  `AuditEvent` yet. One serialized writer lock (per-Work-Order chains if volume grows).

## How step 10 works
- `factoryd -risk=rules` (`FACTORY_RISK=rules`, requires `-agent=http` and GitHub credentials: App or `GITHUB_TOKEN`) swaps the fake for
  `internal/risk/rules`. `-risk=fake` (default) keeps `-fake-risk=low|medium|high`.
- **Diff source: GitHub compare API** (`GET /repos/{repo}/compare/{base_branch}...{head_sha}`, paged 50 at a time via
  `forge.GitHub.Compare`), not a local git diff. Compare is keyed by the exact SHA CI verified, needs no PR number (the
  `RiskRequest` carries none) and no clone on the scorer's side, so the same scorer runs unchanged next to the AWS risk
  service. Cost: GitHub lists at most 300 files; at that cap the scorer fails closed (high, "cannot be scored"). Patches
  are missing for binary or huge files, so test-removal counting skips those; deleted or net-shrunk test files are still
  caught from the file status and line counts.
- **Rules** (all in `rules.DefaultConfig()`, one place to tune). The level is the maximum severity of any finding; every
  finding becomes a reason string (`high: ...`, `medium: ...`), highest first; a clean diff still gets a `low:` summary reason.

| Rule | Default | Level |
|---|---|---|
| Files changed | >= 10 / >= 30 | medium / high |
| Lines changed (additions + deletions) | >= 200 / >= 800 | medium / high |
| Path matches the Work Order's `forbidden_paths` (checked on the new and the previous name; matching is as lax as the agent's `fnmatch`, never stricter) | any | high |
| CI config (`.github/**`, `.buildkite/**`, `.gitlab-ci.yml`, `Jenkinsfile`), factory policy (`.factory/**`, `CODEOWNERS`), secrets (`.env*`, `*.pem`, `*.key`) | any | high |
| Agent instructions (`AGENTS.md` in any folder): the agent puts this file in its system prompt (spec 256) | any | high |
| Auth/security dirs, Dockerfiles and Compose files, Terraform/Helm/k8s | any | medium |
| Migration dirs (exempt for `migration` work) | any | medium |
| Dependency manifests and lockfiles (exempt for `dependency-upgrade`, `cve-patch`) | any | medium |
| Test file deleted, net-shrunk (more lines removed than added), a test declaration removed (net), or a skip marker added (invariant 7) | any | high |
| Source changed with no test file changed (`feature`, `bugfix` only) | any | medium |
| Test tooling (spec 266): `conftest.py`, pytest configuration files, modules and packages named after the runner | any | high |
| Truncated or empty diff | | high / medium |

- Green lane stays as before (`GreenLaneEligible`, invariant 5): only `low` within the ceiling lands without a human.
  Because a medium finding already blocks A3 landing, a `feature` Work Order (ceiling A2) always waits for a human anyway.
- Reasons reach the evidence chain: `risk.scored` now carries `attrs.reasons` (joined with ` | `) next to `level` and
  `score`; `make demo-audit` has a `risk_reasons` column for them. No workflow step moved (`RiskResult.Reasons`
  already existed), so no `GetVersion`.
- Defense in depth: the forbidden-path check here is a second line after the agent's workspace sandbox, before the step-9
  Cedar gate exists. It is a heuristic on paths and line counts, not a semantic review: blast radius, mutation score
  and history (P07-D01) are not in v1.
- Validation (2026-12-11): table tests for every rule and glob form; `TestRiskReasonsReachAuditEvent` drives the workflow;
  `forge` tests cover compare pagination and the 300-file cap. The scorer was also run against the real GitHub compare
  responses of `tmorais/factory-sandbox` PRs #1 and #2 (`requirements.txt` only, +1/-1 and +2/-2): `low`, reason
  `low: 1 files, N lines changed; no sensitive, forbidden or test-weakening changes`.
- Live run (2026-12-11, tmorais/factory-sandbox#3): `requirements.txt` +2/-2 scored `low` (`low: 1 files, 2 lines changed; no
  sensitive, forbidden or test-weakening changes`), reason in `risk.scored`.
- Gaps: thresholds are repo-agnostic constants (no per-repo override); no generated-file detection; test-declaration
  patterns cover Go, Python, JS/TS and JUnit only; a scorer error fails the workflow (`risk scoring failed`) instead of
  escalating to a human.

## How step 9 works
- Decision: ADR-0018. The policy gate is now a port, `playbook.PolicyGate` (`Evaluate(GateRequest) -> GateDecision`), run by
  the `EvaluateGate` activity right after `risk.scored`. `factoryd -policy=legacy` (`FACTORY_POLICY`, default) keeps the Go
  rule (`workorder.GreenLaneEligible`); `-policy=cedar` evaluates the Cedar files with `cedar-go` v1.9.4, in process.
- **Single source of truth:** `policies/landing.cedar` (+ `landing.cedarschema`), embedded into the binary
  (`policies.FS`). The `aws` profile loads the same files into Verified Permissions / AgentCore Policy (noted, not built).
- **Request shape:** principal `Factory::Approver::"green-lane"`, action `Factory::Action::"approve_land"`, resource
  `Factory::Change::"<work-order-id>@<sha>"` with attributes `autonomy_rank`, `max_autonomy_rank` (from
  `workorder.MaxAutonomy`, so charter.go stays the only home of ceilings), `risk_rank`, `risk_ceiling_rank`,
  `forbidden_hit_count`, `tests_weakened_count`, `verification_changed`.
- **Policies (default deny):**

  | `@id` | Effect | Fires when | Outcome |
  |---|---|---|---|
  | `green-lane` | permit | autonomy >= A3, within the class ceiling, risk `low`, risk <= Work Order ceiling | `allow-land` |
  | `forbidden-paths` | forbid | a changed path (new or previous name) matches `forbidden_paths` | `deny` |
  | `tests-weakened` | forbid | test file deleted/shrunk, test removed, skip marker added | `deny` |
  | `verification-changed` | forbid | a CI/verification definition changed (`ci-config` path rule) | `deny` |

  A permit with no forbid lands; a forbid always wins; nothing firing means `require-human`. `deny` finishes the Work
  Order `rejected` (`denied by policy <ids>: ...`); no human signal can override it.
- **Facts come from the risk scorer** (`RiskResult.Facts`, filled by `-risk=rules`): Cedar cannot glob against attribute
  values, so path matching stays in Go (the scorer's fnmatch-lax matcher, unchanged) and Cedar decides on the result.
  With `-risk=fake` there are no facts: startup warns, and only the green-lane/human split works.
  The real lander refuses to start in that state (spec 269).
- **Evidence (P09):** one `gate.decided` audit event with `attrs.outcome`, `engine` (`cedar-go` or `go`), `policy_ids`
  (determining policies, comma separated), `policy_version` (12-hex hash of the policy files) and `reason`;
  `gate.green-lane` is still emitted on allow. `make demo-audit` has `gate_outcome`, `policy_ids`, `policy_version` columns.
- **Fail closed:** a Cedar evaluation error, a gate error or an unknown outcome yields `require-human` (never allow), with
  the cause in `attrs.reason`. Unparseable policy files fail factoryd startup. The kill switch is still checked
  separately before land (invariant 3).
- **Workflow versioning (invariant 6):** the gate call is behind `workflow.GetVersion("policy-gate-port")`; runs started
  before keep the inline rule and emit no `gate.decided`.
- **Parity:** `TestGreenLaneParityWithGoRule` checks Cedar == `GreenLaneEligible` over the full autonomy x risk x ceiling x
  work-class matrix (valid combinations). Cedar is intentionally stricter in one place: autonomy above the class ceiling
  (e.g. a feature at A3, which the API rejects at creation anyway) requires a human.
- **Closes the step 3 gap partially:** forbidden paths, test weakening and CI-definition changes now hard-deny landing
  on the exact SHA. The branch is still pushed before the gate runs (the check is at land, not at push), so a denied
  change leaves an open PR/branch for a human to look at; a pre-push check remains a gap.
- Live run (2026-12-11, tmorais/factory-sandbox#3): `gate.decided` with `outcome=allow-land`, `engine` cedar-go, followed by
  `gate.green-lane`; the Lander merged.
- Gaps: "verification command changed" is approximated by a changed CI definition (the Work Order's own
  `verification_command` cannot be altered by the agent, invariant 7, and the scorer does not parse Makefiles);
  the Cedar schema is not machine-validated in process (cedar-go validates syntax only; AVP / the Cedar CLI will);
  no per-repo or per-class policy overrides; policy changes need a factoryd restart.

## Live end-to-end run (2026-12-11)
`FACTORY_AGENT=http FACTORY_CI=container FACTORY_RISK=rules FACTORY_LANDER=github FACTORY_POLICY=cedar make up-app`,
GitHub App auth, Postgres store and audit, Work Order `wo-2026-900001` on `tmorais/factory-sandbox`.

- **gemma4 (default model): failed closed.** The first commit dropped the trailing newline, `make verify` failed, and the
  Auto-Fix attempt got the output tail but rewrote the file identically → `NoChanges` → Work Order `failed`, PR left
  open. The sandbox's `verify` prints nothing on failure (`test -z ...`), so the tail does not say what is wrong.
- **qwen3.8:27b (`FACTORY_MODEL_ID=qwen3.8:27b`): landed** on the same PR (tmorais/factory-sandbox#3): agent → checks passed → risk `low`
  → Cedar `allow-land` → Lander squash-merge `9a8a77d`. `make audit-verify`: chain OK, 57 events.
- Follow-up: the Ollama default is now `qwen3.8:27b` (ADR-0014 open question 2). Gap: a failed Work Order leaves its PR open with no comment saying why.

## How step 11 works
- **Opt-in** (ADR-0019): nothing happens unless `OTEL_EXPORTER_OTLP_ENDPOINT` (or the `_TRACES_` / `_METRICS_` variant) is set. `make up-app` and
  `make run` stay offline. `make up-otel` starts the Compose profile `otel` (`otel/opentelemetry-collector-contrib:0.167.0`, `jaegertracing/jaeger:2.23.0`
  in-memory) and sets the variable for factoryd (`http://otel-collector:4317`, gRPC) and the agent (`http://otel-collector:4318`, OTLP/HTTP). `make jaeger` opens
  the UI at http://localhost:16686; Collector config is `deploy/local/otel/collector.yaml`. With `make run` on the host, point at the published
  ports: `OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317 make run`. Standard `OTEL_*` variables (service name, resource attributes, headers) are honoured.
- **Traces (factoryd):** the Temporal tracing interceptor gives `StartWorkflow`, `RunWorkflow`, `StartActivity:*`, `RunActivity:*` in one trace per Work Order run;
  the activities add `factory.agent.run`, `factory.agent.autofix`, `factory.ci.checks`, `factory.risk.score`, `factory.gate.evaluate` (attributes
  `factory.gate.outcome`, `factory.gate.engine`) and `factory.land`, each with `factory.work_order`. No OpenTelemetry in `workflow.go`
  (`TestWorkflowHasNoTelemetry`).
- **Traces (agent):** `agents/src/factory_agents/kit/telemetry.py` enables Strands' built-in telemetry (GenAI semantic conventions: `invoke_agent`, `chat`
  with model and token usage, `execute_tool` with tool name). factoryd injects `traceparent` into the agent call (`internal/agenthttp`); the HTTP runtime
  extracts it and wraps the handler in `agent.invocation`, so the agent's spans join the Work Order trace.
- **No content in traces.** Strands records prompts, model output and tool arguments/results (file contents) as span events by default. The agent sets
  `OTEL_SEMCONV_STABILITY_OPT_IN=gen_ai_unredacted_attributes=` before Strands starts (unless you set it), which redacts all of those; names, token counts
  and latency stay. Setting that variable yourself, for example to allow `gen_ai.input.messages`, is the explicit way to capture content.
- **Metrics** (Collector exposes them for Prometheus at http://localhost:8889/metrics): `factory.workorders` (counter by `status`; terminal statuses give
  outcome counts), `factory.lander.slot_wait` and `factory.lander.land_duration` (histograms in seconds by `outcome`, `repo`; the ADR-0004 signals, only
  recorded when the lander is on). The slog line from step 6 stays.
- **Trust boundaries:** ci-runner keeps its `internal` network and has no telemetry variables and no route to the Collector. The agent still has an explicit
  env allowlist (two OTEL variables added; no `GITHUB_TOKEN`). The otel-only relay publishes Jaeger and Collector endpoints on 127.0.0.1. Exporter failures log a warning and never fail a Work Order.
- **Smoke (2026-12-11, `FACTORY_AGENT=fake make up-otel`, `make demo-create`):** Jaeger showed one `factoryd` trace of 53 spans (workflow, every activity,
  the seven `factory.*` spans) and `factory_workorders_total{status="running|landed"}` on :8889. A real agent call (gemma4 on host Ollama, a one-file
  workspace, `traceparent` sent by curl) produced `invoke_agent`, `chat` (input/output tokens), `execute_tool read_file` and `agent.invocation` in the same
  trace; the file's content did not appear anywhere in the trace, `REDACTED` did. Not run: the full `FACTORY_AGENT=http` path (needs GitHub credentials).
- **Gaps:** Jaeger is in-memory (traces vanish on restart); no logs signal; no trace id in audit events yet (P09-D02); the agent OTLP endpoint differs from
  factoryd's (HTTP vs gRPC) because the Python exporter in the image is HTTP-only; `factory.lander.*` histograms use `repo` as an attribute (fine for a few
  repos, drop it if cardinality grows); the Collector config has no sampling.

## How step 13 works

Decision: ADR-0014 fitness function ("AWS is optional"), invariant 9. CI proves the `local` profile needs nothing from AWS.
No new tool, so no new ADR: the guards are a Go test, a pytest and three shell scripts, all in the repo.

| Guard | Where | What it checks |
|---|---|---|
| Go import guard | `internal/archtest/aws_imports_test.go` (in `make test-go`) | `go list -test -deps ./...`: no package outside an `aws` path element reaches `github.com/aws/aws-sdk-go-v2/...`, directly or transitively |
| Python import guard | `agents/tests/test_aws_imports.py` (in `make test-agents`) | `ast` walk of `agents/src`: `boto3`, `botocore`, `aioboto3`, `bedrock_agentcore`, `strands.models.bedrock` appear only in `dependency_upgrader/app.py` (AgentCore entrypoint) and `kit/models.py` (explicit `bedrock` provider branch) |
| No credentials | `scripts/ci-no-aws-credentials.sh` | fails on any `AWS_*` variable (except `AWS_EC2_METADATA_DISABLED`, which CI sets) or a `~/.aws` directory |
| AWS blocked | `scripts/ci-block-aws.sh` | sinkholes `<service>.<region>.amazonaws.com` (about 25 services x 12 regions plus global STS/IAM/S3) in `/etc/hosts`, then asserts `sts.amazonaws.com` and `bedrock-runtime.us-east-1.amazonaws.com` fail and GitHub, PyPI and the Go proxy still answer; for containers and image builds, rejects DNS queries for any `*.amazonaws.com` name with iptables (`DOCKER-USER`, plus root's non-loopback queries in `OUTPUT` for user-defined networks) |
| AWS blocked in containers | `scripts/ci-check-aws-containers.sh` | from a container on the default and on a user-defined network and from an image build with the current builder: `sts.amazonaws.com` and `bedrock-runtime.us-east-1.amazonaws.com` fail, `github.com` answers |
| Compose demo | job `compose-demo` | `.env.example` (provider `ollama`, everything else fake), `make up-app`, `make demo-create`, poll until `status=landed`, `make audit-verify` |

Every job in `ci.yml` runs the credential check and the block first; the jobs that run containers or build images
then run `ci-check-aws-containers.sh`. The workflow sets
`AWS_EC2_METADATA_DISABLED=true` and nothing else AWS.

**Why a Go test instead of depguard.** `go list -deps` also catches transitive imports (a helper that re-exports the SDK), needs no
new binary or version pin, and runs in plain `go test ./...` on any machine. depguard would add a tool, an ADR and a config
to answer a question the toolchain already answers. The guard is the only thing that decides what "aws adapter" means: a path
element named exactly `aws` (so `internal/store/aws` passes, `internal/awsome` does not). The Python side uses the same idea
with `ast` rather than import-linter, because the rule is "these roots only in these two files", which is 30 lines of stdlib.

**Compose demo and the agent.** With `FACTORY_AGENT=fake` factoryd never calls the agent, but `agent-upgrader` is part of the
`app` profile and `--wait` needs it healthy. Verified: it starts and goes healthy with `FACTORY_MODEL_PROVIDER=ollama` and no Ollama
reachable (Ollama is only contacted on an invocation), so the demo needs no secret and no model. An empty provider makes it exit (fail closed).

**Run locally.**
```
go test ./internal/archtest -count=1 -v
cd agents && python -m pytest -q tests/test_aws_imports.py
scripts/ci-no-aws-credentials.sh        # fails if your shell has AWS_* set or ~/.aws exists
cp deploy/local/.env.example deploy/local/.env && make up-app && make demo-create   # then poll demo-get; make audit-verify
```
`ci-block-aws.sh` edits `/etc/hosts` and iptables and refuses to run unless `CI=true`.

**Proven to fail** (not committed): a `_ "github.com/aws/aws-sdk-go-v2/aws"` import in `internal/api` made
`TestAWSSDKOnlyInAWSAdapters` fail naming `internal/api` and `cmd/factoryd`; `import boto3` appended to `kit/budget.py` failed
`test_aws_imports_only_in_aws_modules` naming that file; `AWS_ACCESS_KEY_ID=x scripts/ci-no-aws-credentials.sh` exits 1.

**Gaps.**
- The `/etc/hosts` sinkhole covers the runner, not containers: Docker's resolver ignores the host's hosts file. Compose services are
  covered by having no AWS credentials, no SDK in the images (checked in the `images` job) and the provider choice, not by a network block.
- `/etc/hosts` has no wildcards: a service or region missing from the list is not blocked. The credential check is what makes
  a missed call harmless (it would fail unauthenticated).
- The Go guard sees the main module only; `test/e2e` is a separate module (Temporal pulls the SDK there as an indirect dependency
  and nothing imports it).
- `kit/models.py` is allowed to import the bedrock provider; the guard does not prove the import stays lazy. The `images` job's
  `bedrock_agentcore` check and the fail-closed provider test cover the runtime side.

## How step 12 works

- **Already in place (verified, not redone):** images run as `USER 10001`/`10002`; every service of the app profile has `read_only: true` with a `tmpfs` for `/tmp`, `cap_drop: ["ALL"]`, `no-new-privileges`; nothing mounts the Docker socket; ci-runner is on an `internal: true` network with no proxy.
- **Design (ADR-0020):** every container that talks outside sits on `internal: true` networks only, so it has **no route out**. Its single exit is a Squid forward proxy that allows listed `host:port` pairs and ends with `http_access deny all`. Clients get `HTTP(S)_PROXY` plus `NO_PROXY` for internal names. A client that ignores the variables fails with "no route", it does not leak.

  | Network (all `internal`) | Members |
  |---|---|
  | `control` | temporal, flagd, factoryd |
  | `agent-net` | factoryd, agent, host-edge, otel-collector |
  | `agent-egress` | agent, egress-agent |
  | `gh-egress` | factoryd, egress-factoryd |
  | `ci` | factoryd, ci-runner |
  | `store` | factoryd, postgres |
  | `obs` | factoryd, jaeger, otel-collector, host-edge-otel |

  `default` (not internal) holds only what must publish a port or reach the outside: temporal, flagd, postgres, the proxies, host-edge and host-edge-otel.
- **Allow-list:**
  - `egress-agent`: the model endpoint from `FACTORY_MODEL_PROVIDER`. `ollama` allows the host:port of `OLLAMA_HOST` (default `host.docker.internal:11434`, resolved through `extra_hosts: host-gateway`, so it works on Docker Desktop and Linux); `anthropic` allows `api.anthropic.com:443`; an unset provider allows nothing. Telemetry bypasses the proxy (collector is in `NO_PROXY`).
  - `egress-factoryd`: `github.com:443`, `api.github.com:443`. Temporal, flagd, postgres, agent, ci-runner and collector are internal and in `NO_PROXY`. Go (net/http, gRPC) and git honour the variables.
- **Add a host:** put it in `deploy/local/.env` as `FACTORY_EGRESS_ALLOW_AGENT=pypi.org:443,files.pythonhosted.org:443` or `FACTORY_EGRESS_ALLOW_FACTORYD=ghe.example.com:443` (comma separated `host:port`, exact host names, no wildcards), then `make up-app` again. For a GitHub Enterprise `GITHUB_API`, add its host too. Review every addition as a trust decision.
- **Published ports:** Docker cannot publish ports from containers on internal-only networks, so `host-edge` (socat) listens on `127.0.0.1:8080` and `127.0.0.1:8090` and relays to factoryd and the agent over `agent-net`. factoryd now binds loopback only (it was all interfaces). factoryd to agent traffic does not use `host-edge`.
- With the `otel` profile, `host-edge-otel` forwards loopback ports 4317 and 4318 (OTLP), 8889 (metrics) and 16686 (Jaeger UI and API) over `obs`. Jaeger and the Collector have no direct external route.
- **Jaeger** now has `read_only: true`; the in-memory all-in-one image started and served traces with no writable path (uid 10001).
- **Check:** `make egress-check` (needs `make up-app`) runs inside agent, factoryd and ci-runner. It proves direct connects fail, the proxy answers 403 for example.com, `*.amazonaws.com` (sts, bedrock-runtime, s3), the metadata address, GitHub (from the agent), other host ports and a second model provider, that factoryd reaches only GitHub, that the agent cannot resolve temporal, flagd, postgres or ci-runner, and that ci-runner cannot resolve any proxy. The agent never reaches api.anthropic.com (it uses `model-gateway`), and on Ollama only `POST /api/chat`, `GET /api/tags` and `GET /api/version` pass (spec 298). With Ollama up it also checks the model endpoint answers 200 through the proxy; `EGRESS_CHECK_SKIP_MODEL=1` skips that (CI).
- **Check, otel profile (#60, `docs/specs/60-egress-check-otel.md`):** `EGRESS_CHECK_OTEL=1 make egress-check` after `make up-otel` also probes Jaeger and the Collector from their own network namespace (no internet egress by IP or DNS, published ports on `127.0.0.1` only, factoryd reaches the Jaeger query API). Only `host-edge-otel` publishes the four telemetry ports (#73).
- **Trust boundaries:** the agent sees only the model endpoint and the collector; factoryd sees only GitHub and its internal peers; ci-runner sees `citree`. Proxy containers hold no secrets and are non-root, read-only, no capabilities. Proxy access logs (host, port, status; no payloads, TLS stays end to end) go to container logs.
- **Gaps:** (1) the allow-list is by host and port, not content: an allowed host can still receive exfiltrated data (GitHub accepts pushes by design; Ollama on the host is trusted). (2) The proxies and the collector sit on `default` and so have direct egress themselves; only the agent, factoryd and ci-runner are confined. (3) Agent-side verify commands that download dependencies now fail unless the host is added (the ci-runner never could). (4) Postgres, temporal and flagd also join `default` to publish their ports; they hold no model or GitHub credentials. (5) Not a defence against a kernel or Docker escape; plain Docker, trusted repos only (ADR-0014). (6) Squid needs IPv6 disabled in its own netns to reach `host.docker.internal` when it has an unroutable AAAA record. (7) `host.docker.internal:11434` allows whatever listens on that port, bound to the host.

## Step 14: Factory Console ✅
The standalone web app reads the Factory API (ADR-0015, ADR-0023). Open `http://127.0.0.1:8088/` in local Compose.
The embedded `/console` pages and stylesheet returned by factoryd were retired in #44 after [parity verification](../../proofs/pr-145/PROOF.md). Those URLs now return 404.

| View | Shows | Data (step that unlocks it) |
|---|---|---|
| Fleet | Status/class counts, land and auto-fix rate, spend, Work Orders table with filters | Temporal visibility, store `List` (7), audit (8) |
| Work Order | Status, reason, branch/PR/SHA, attempts, checks verdicts with output tail, risk, approver, cost vs. budget | Store + Temporal query, timeline from audit (8) |
| Agent runs | Per invocation: model, tokens, cost, duration, tool-call names, redacted summary | OTel GenAI spans (11) |
| Queue | Position and wait per repo | Lander (6) |
| System | Kill-switch flags, health of Temporal, flagd, agent, ci-runner | flagd + `/ping` probes (v0) |

Links out: Temporal UI for workflow history, Jaeger for traces (11), GitHub for PRs, optional Grafana for SLO panels.

### Read model (ADR-0015, P10-D06)
The Console reads JSON from `GET /v1/workorders?status=&class=&repo=&since=&limit=&cursor=`
(limit 1..200, default 50; the response carries `next_cursor` and `temporal_visibility`), `GET /v1/workorders/{id}/timeline`
and `GET /v1/system`. `GET /v1/workorders/{id}` is unchanged.

- **List source.** The store is the page source (`workorder.Store.List`, memory and Postgres, one contract suite; migration
  `0002` adds the index), so filters and paging are exact. Temporal visibility (`ListWorkflow`, last 200 executions, joined
  by workflow ID = Work Order ID) only adds execution status and times. If visibility fails, the list still renders and says so.
- **Timeline.** `pgaudit.Sink.EventsFor` (Postgres, at most 500 events, chain order) and the same method on `fakes.Audit`.
  Attribute values are cut at 500 characters and keys that look like prompts or secrets (`prompt`, `token`, `secret`,
  `api_key`, ...) become `[redacted]`. Without an audit reader the page says "Audit read path unavailable".
- **Flag.** `-temporal-ui` / `TEMPORAL_UI_URL` (browser-facing, default `http://localhost:8233`) builds the Temporal links. The self-hosting overlay sets it to `off`: it publishes no Temporal port (spec 298).

### Stats, metrics and live data
- `/v1/stats` (window: Go duration or `Nd`, default `24h`, 1m..30d, else 400) reads the store (newest 1000 rows updated in the
  window; `truncated` says when cut) and, for auto-fix rate and spend, the audit trail of the newest 100 terminal Work Orders.
  Returns counts by status and work class, `land_rate` (landed / terminal), `auto_fix_rate`, `duration_seconds` p50/p90
  (created to last status update, terminal only) and `spend.agent_usd` (sum of `agent.completed` `cost_usd`; auto-fix cost is not
  in the audit trail, so a lower bound). A figure with no data (empty window, no audit reader) is `null` with a `reason`.
- `/metrics` is an in-process Prometheus reader on the OTel meter (pull only, no egress, no `OTEL_EXPORTER_OTLP_ENDPOINT`
  needed): `factory_workorders_total{status}`, `factory_workorders_created_total{work_class}`,
  `factory_workorders_duration_seconds{status,work_class}`, `factory_lander_slot_wait_seconds` and
  `factory_lander_land_duration_seconds{outcome,repo}`. No Work Order ID, SHA or PR labels.
- `GET /v1/runs/{id}/agent?limit=` (spec `docs/specs/42-agent-runs.md`, limit 1..50, default 20; `{id}` is the Work Order ID, 404
  if unknown): per `invoke_agent` span, model, tokens in and out, duration, tool-call names and a redacted one-line summary,
  read with one bounded call (3 s, 8 MiB, 7-day lookback) to the Jaeger query API (`-jaeger-query` / `JAEGER_QUERY_URL`, set by
  `make up-otel`; reached over the new internal `obs` network, direct, not through the egress proxy). Only allow-listed span
  fields are copied (never tags, logs, prompts, tool arguments or results). Cost is the Work Order total from `agent.completed`
  audit events (Strands spans carry none). With Jaeger off or failing, the response is `status: "degraded"` with a `reason` and
  still carries the audit-derived cost and runs. Deep links use the browser-facing `-jaeger-ui` / `JAEGER_UI_URL` (default `http://localhost:16686`).
  Work Order detail restricts Jaeger links to the local UI.
- Queue read path (#43, `docs/specs/43-queue-view.md`): `GET /v1/queue[?repo=owner/name]` lists, per repo, the slot holder,
  the waiters (position in arrival order, wait so far; max 100 per repo, 50 repos) and points at the slot-wait and land-duration
  histograms on `/metrics` for history. `GET /v1/workorders/{id}` gains a `queue` field while that Work Order holds or waits
  for a slot. The state is in memory in the factoryd that runs the worker (`internal/queueview`, fed by the Lander): complete with
  the in-process lock, partial with the Postgres lock (other factoryd are invisible), empty after a restart until Temporal
  retries in-flight lands, and `available:false` on an API-only factoryd or `-lander=fake`. Read-only: no reorder or skip.
- `GET /v1/events` (spec `docs/specs/40-sse-events.md`) is a read-only SSE stream of Work Order changes
  (`event: status`, list-summary fields only; filters `status`, `class`, `repo`). Each stream polls `Store.List(Since)` every
  1 s (no migration, works for the memory and Postgres stores and across processes), so a change reaches the client within
  about 1 s; changes between polls collapse to the newest state. No replay on connect; `Last-Event-ID` resumes
  (`event: resync` if over 1000 changed); `: keepalive` every 15 s; at most 32 streams, then `503` with `Retry-After`.

New Grafana panels are optional and deferred. The AWS profile calls for SSO. Keyset paging is
stable for a static set. A Work Order updated between two page loads can move across pages.

### How the console works (v1 web app, ADR-0023)
- **Stack:** plain TypeScript and standard web components, compiled by `tsc` to native ES modules (no bundler, `typescript` is the only
  devDependency, zero runtime dependencies). Node runs only in the image build stage. `make test-console` runs the strict build and
  `node:test` on the compiled JS; tests reference their feature scenarios.
- **Code:** `console/src`. `router.ts` is a hash router (`#/`, `#/?status=&class=&repo=&limit=&cursor=`, `#/workorders/<id>`, `#/system`),
  so a reload or a shared link restores the view. `api.ts` is the same-origin `/v1` client. `views.ts` turns data into a node tree, and
  `vnode.ts` turns the tree into DOM with text nodes only (no `innerHTML`, tags and links allow-listed). `components.ts` holds the custom
  elements: `<sf-app>` picks `<sf-fleet>`, `<sf-workorder>`, `<sf-system>` from one route table. Stats tiles, SSE, agent runs and the queue
  add a route and an element there.
- **Serving:** Caddy (`deploy/docker/console/Caddyfile`) serves `/srv` and proxies `GET` and `HEAD` on `/v1/*` to `factoryd:8080`; other methods
  get 405. Every response carries `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self'; ...` (no inline, no other origin).
- **Image:** `deploy/docker/console.Dockerfile`, node build stage then alpine with the Caddy binary (about 70 MB); `USER 10001`, read-only rootfs,
  `cap_drop: ALL`, `no-new-privileges`. The stock Caddy binary has a file capability the kernel refuses under `cap_drop: ALL`, so the Dockerfile copies it without the xattr.
- **Network:** service `console` sits on the new `internal: true` network `console-net` with factoryd and `host-edge`; no proxy, no `default` network, so no route out.
  `host-edge` publishes `127.0.0.1:${FACTORY_CONSOLE_PORT:-8088}` (open `http://127.0.0.1:8088/`). `make egress-check` proves the console cannot reach the internet or
  any peer but factoryd, runs as uid 10001 on a read-only root, refuses `POST /v1`, and is published on loopback only by `host-edge`.

## Submission and decision tokens (spec 320)

`POST /v1/workorders` and `POST /v1/workorders/{id}/decision` need a bearer token: the owner's, or the reviewer's for
feature, refactor and bugfix at A0 through A2. factoryd holds only the SHA-256 digests and no other container is given
anything.

- `make up-app`, `make up-otel` and `make run` use `FACTORY_DECISION_OWNER_SHA256` from the shell or
  `deploy/local/.env`. With none set, `scripts/demo-token.sh` creates a throwaway token for the stack in the
  git-ignored `deploy/local/.demo-token`; `make demo-create` and `make demo-sandbox` pass it to `curl` on stdin, and
  `make down` removes it. That token is a full owner token: set your own digest on any stack with real credentials.
- With your own digest: `make demo-create KEYCHAIN=<item>`.
- Starting the stack with `docker compose` directly sets no throwaway token.
- `scripts/console-demo.sh` keeps a token of its own in its state directory.
- `make egress-check` checks that no submission or decision without a token is accepted.

## Feedback intake (spec 278, ADR-0028)

A private inbox: you record feedback, decide on it, and only the text you approve becomes a GitHub issue. Off by default.

1. `make setup-env` adds a database key for this machine to `deploy/local/.env`.
2. Set `FACTORY_DECISION_OWNER_SHA256` (spec 69) and the GitHub App credentials there. The App needs **Issues read/write**
   on the target repo (`tmorais/factory-sandbox`).
3. `make up-intake`, then:

```sh
make intake-add FILE=feedback.md GROUP=export-bug   # title on line 1, text below
make intake-list STATE=new
make intake-show ID=cand-…                          # prints the revision
make intake-decide ID=cand-… REV=1 ACTION=approve CLASS=bugfix TARGET=tmorais/factory-sandbox FILE=issue.md
make intake-decide ID=cand-… REV=1 ACTION=decline FILE=reason.txt
```

The token is typed at a hidden prompt; `KEYCHAIN=<item>` reads it from the macOS Keychain instead. `factory-kill-intake`
(or the global flag) holds approved candidates unpublished. `make test-intake` runs the store tests against a throwaway
database, and `make egress-check` checks the database's network when it is running.

## Golden tasks: comparing models (spec 258)

`evals/` holds 10 small Go and Python tasks. The runner gives each one to the factory's agent handler and then runs
checks the agent never sees. The factory stack is not needed: the evals have their own internal network with only an
egress proxy on it, and the runner refuses to start when anything else is attached.

```sh
make setup-agents
# The agent and check image, built from this checkout. Rebuild after any agent change.
docker build -f deploy/docker/agent.Dockerfile --target agent-selfhost \
  -t software-factory/agent-eval:local .
# The agent container's only way out (ADR-0020). Run again when you change provider.
export FACTORY_MODEL_PROVIDER=ollama   # or anthropic
docker compose -f deploy/local/docker-compose.evals.yml up -d --build

# Local model (nothing billed)
FACTORY_MODEL_ID=qwen3.8:27b agents/.venv/bin/python -m factory_agents.evals.runner

# Hosted model (bills). Use a key that has its own spend limit.
export FACTORY_MODEL_PROVIDER=anthropic
docker compose -f deploy/local/docker-compose.evals.yml up -d --build   # now allows Anthropic
read -rs ANTHROPIC_API_KEY && export ANTHROPIC_API_KEY
FACTORY_MODEL_ID=claude-haiku-5-5 agents/.venv/bin/python -m factory_agents.evals.runner --paid --max-total-usd 5
```

- Start with one task (`--task py-bugfix-median`) before a full run.
- Every agent attempt and check runs in its own throwaway container, with no bind mounts and no healthcheck. The
  key is sent to the agent container on stdin, not as a container setting; checks get no key and no network. There is
  no option to run on the host.
- Results go to `.proofs/evals/<time>-<model>/` (`results.json`, `results.md`), updated after each task.
- Compare runs only when they show the same task set digest and image ID.
- `--max-total-usd` stops before a task whose `max_usd` no longer fits. Spend limits are approximate: the request in
  flight is not bounded, and a timed-out request is not counted. Use a key with its own spend limit.
- Remove the proxy afterwards: `docker compose -f deploy/local/docker-compose.evals.yml down`.

## Known gaps vs. `aws`
- **Isolation:** containers, not microVMs. Do not point the local factory at untrusted repos.
- **Gateway:** no central model/tool gateway; the agent holds the API key and enforces its own budget.
- **Merge queue:** serial, no speculative batching. Fine for one developer's repos, not for monorepo load.
- **Evidence:** audit is tamper-evident (hash chain), not tamper-proof (no Object Lock).
- **Offline:** github.com and the Anthropic API need internet. Fully offline = Ollama + fake Lander/CI.
