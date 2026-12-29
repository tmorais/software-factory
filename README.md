# software-factory

A software factory: AI agents make code changes, and the factory decides whether each change is safe to land.
It follows Uber-style verification loops (agent → PR loop with Auto-Fix → risk → policy gate → land) behind an
AI-DLC plan contract, the **Work Order**. Production targets AWS; the whole loop also runs locally on Docker with no
AWS account ([ADR-0014](docs/blueprint/decisions/ADR-0014-local-first-aws-optional.md)).

The design lives in [`docs/blueprint/`](docs/blueprint/README.md): 15 pillars, 27 ADRs and a generated decision log.
Rules for anyone (human or agent) changing code are in [`AGENTS.md`](AGENTS.md).

- [Status](#status-local-profile-complete-aws-adapters-next)
- [Quick start](#quick-start)
- [Architecture](#architecture)
  - [Hybrid development workflow](#hybrid-development-workflow)
  - [C4 level 1: system context](#1-system-context-c4-level-1)
  - [C4 level 2: containers](#3-containers-c4-level-2-and-trust-boundaries)
  - [C4 level 3: components](#7-components-c4-level-3-and-code-map)
- [Self-hosting & contributing](#self-hosting--contributing)
- [Where to start reading](#where-to-start-reading)
- [Glossary](#glossary)
- [Next slices](#next-slices)

## Status: Local profile complete; AWS adapters next

All 14 steps of the local profile ([`01-local-profile.md`](docs/blueprint/platform/01-local-profile.md)) are built.
Real adapters landed `tmorais/factory-sandbox#3` end to end with no AWS account or credentials.

| Piece | State |
|---|---|
| Work Order v0 contract (schema + Go + charter rules) | Built, tested, drift-guarded (`TestSchemaMatchesGoTypes`) |
| Playbook workflow on Temporal (kill switch, Auto-Fix, budget, policy gate, land, versioned replay) | Built, tested (unit + real Temporal e2e + Compose restart recovery) |
| Factory API v1 + read model + SSE (`/v1/workorders`, `/decision`, `/timeline`, `/events`, `/queue`, `/system`, `/stats`, `/runs/{id}/agent`, `/metrics`) | Built, tested |
| Kill switch on OpenFeature + flagd (global, per-class, per-repo self-hosting; fail-closed) | Built, tested against real flagd |
| Strands agent kit + dependency-upgrade agent (local HTTP + AgentCore entrypoints, container image) | Built, tested without model calls; smoke-tested on Ollama |
| Model provider config (`anthropic` / `ollama` / `bedrock`, explicit & fail-closed) | Built, tested |
| Hybrid agent runner (plan → local implement → isolated verify → review → push, [ADR-0026](docs/blueprint/decisions/ADR-0026-hybrid-routing.md)) | Built, default `-agent=hybrid` |
| Single-provider agent runner (`factoryd -agent=http`) + GitHub App auth (`GITHUB_APP_*`, `GITHUB_TOKEN` fallback) | Built; live runs on `tmorais/factory-sandbox` |
| Container CI (`factoryd -ci=container`, exact-SHA checkout, `ci-runner`, GitHub check runs, `ci-runner-selfhost` offline `make verify`) | Built; Auto-Fix healed a failing check on `tmorais/factory-sandbox#2` |
| Rules-only risk scorer (`factoryd -risk=rules`, GitHub compare diff rules, test-weakening & forbidden-path facts) | Built; live run on `tmorais/factory-sandbox#3` |
| Cedar policy gate (`factoryd -policy=cedar`, embedded `policies/landing.cedar`, `cedar-go`, [ADR-0018](docs/blueprint/decisions/ADR-0018-cedar-go-in-process-policy-gate.md)) | Built; parity-tested against Go green-lane rule |
| Serial merge queue `Lander` (`factoryd -lander=github`, per-repo PG advisory lock, update-branch re-verify, pinned squash-merge). Each concurrent landing holds one pool connection; raise `pool_max_conns` in `FACTORY_PG_DSN` for more repos at once | Built; live merge on `tmorais/factory-sandbox#3` |
| Postgres Work Order store (`factoryd -store=postgres`, on in `make up-app`, [ADR-0016](docs/blueprint/decisions/ADR-0016-pgx-postgres-work-order-store.md)) | Built; shared contract suite with memory store |
| Audit sink (`factoryd -audit=postgres`, append-only SHA-256 hash chain, on in `make up-app`) | Built; `make demo-audit`, `make audit-verify` (`cmd/auditverify`) |
| OpenTelemetry + Jaeger + Prometheus metrics (`make up-otel`, opt-in, [ADR-0019](docs/blueprint/decisions/ADR-0019-opentelemetry-collector-and-jaeger-local.md)) | Built; GenAI spans redacted by default |
| Container hardening & Squid egress allow-lists (`egress-agent`, `egress-factoryd`, `egress-frontier`, `make egress-check`, [ADR-0020](docs/blueprint/decisions/ADR-0020-egress-allow-list-proxy-local.md)) | Built; CI-checked |
| No-AWS fitness functions (Go/Python import guards, credential & endpoint checks, `compose-demo` CI job) | Built (`internal/archtest`, `agents/tests/test_aws_imports.py`) |
| Factory Console ([ADR-0015](docs/blueprint/decisions/ADR-0015-factory-console-and-run-read-model.md), [ADR-0023](docs/blueprint/decisions/ADR-0023-console-v1-stack.md)) | Built (TypeScript web components, zero bundler/runtime deps, `:8088`) |
| Self-hosting guardrails & Work Order compiler ([ADR-0025](docs/blueprint/decisions/ADR-0025-self-hosting-factory-builds-itself.md), `cmd/wocompile`, `internal/selfruntime`) | Built (A2-only, `make verify`, separate `owner`/`reviewer` credentials, per-repo kill flag) |
| `aws` adapters: AgentCore Runtime, Buildkite, Firehose → S3 Object Lock, DynamoDB, Verified Permissions | Not started |
| IaC / AWS accounts | Not started ([ADR-0013](docs/blueprint/decisions/ADR-0013-iac-tool.md) Proposed, `aws` profile only) |

## Quick start

Prereqs: Docker (required for Compose), plus Go 1.26+, Python 3.12+, Node 22+ and `jq` for host dev and tests.
Hybrid runs require Ollama, Anthropic and GitHub access.
`make doctor` checks your machine (read-only); `make setup` creates `agents/.venv`, `deploy/local/.env` and pulls images.

```bash
# 1. Machine check, one-time setup, and tests
make doctor setup               # check machine, Go modules, Python venv, .env, images
make test test-e2e              # Go + Python unit tests + real in-process Temporal e2e
make test-console               # Console TypeScript strict build + node:test (Node 22+)
# Optional: make test-pg (needs Postgres), make test-integration (flagd), make test-temporal-restart (Compose)

# 2. Zero-credential Console walkthrough (private loopback ports, no secrets, Ctrl-C cleans up)
make demo-console-start         # starts isolated Postgres + Temporal + flagd + simulated worker
make demo-console               # submit N (default 2, max 4) simulated Work Orders
make demo-console-decide ID=wo-YYYY-98NNNN VERDICT=approve

# 3. Full local stack in containers (no GitHub/model keys needed with FACTORY_AGENT=fake)
FACTORY_AGENT=fake make up-app  # factoryd :8080, agent :8090/ping, console :8088, egress proxies, PG store + audit
make demo-create                # submit examples/workorders/dependency-upgrade.json
make demo-get                   # Work Order + live Temporal workflow state
make demo-audit                 # inspect the SHA-256 hash-chained audit rows
make audit-verify               # verify the entire audit chain
make egress-check               # prove containers only reach allow-listed hosts
make down                       # stop everything (keeps pgdata & temporaldata volumes)
```

For host development (`make run`), start only the backing services first:

```bash
make up                         # Temporal (:7233, UI :8233) + flagd (:8013) + Postgres (:5432)
FACTORY_AGENT=fake make run     # Factory API + worker on :8080 (defaults to fakes/memory/legacy except -agent=hybrid)
# Add FACTORY_STORE=postgres FACTORY_AUDIT=postgres to persist to Compose Postgres.
```

Optional telemetry stack (traces + metrics):

```bash
FACTORY_AGENT=fake make up-otel # adds OTel Collector (:4317/:4318, Prometheus :8889) + Jaeger UI (:16686)
make jaeger                     # opens http://localhost:16686
```

Real run against a sandbox repo (uses hybrid by default; configure GitHub App credentials or `GITHUB_TOKEN`, plus
`FACTORY_FRONTIER_API_KEY` and `FACTORY_MODEL_PROVIDER=ollama` in `deploy/local/.env`; see
[`01-local-profile.md`](docs/blueprint/platform/01-local-profile.md)):

```bash
FACTORY_CI=container FACTORY_RISK=rules FACTORY_POLICY=cedar FACTORY_LANDER=github make up-app
make demo-sandbox && make demo-get
```

> **Note on defaults:** `cmd/factoryd` defaults `-agent` to `hybrid`, while `-ci`, `-risk`, `-lander`, `-policy`,
> `-store` and `-audit` default to `fake` / `memory` / `legacy`. `make up-app` enables Postgres for `-store` and
> `-audit`.

Flip the kill switch: set `defaultVariant` to `"on"` for `factory-kill-global` (or `factory-kill-<work-class>`, or
`factory-kill-self-hosting`) in `deploy/flags/factory-flags.flagd.json` (flagd hot-reloads), then submit or advance a
Work Order.

Human gate demo (after `make up`):

```bash
FACTORY_DECISION_OWNER_SHA256="$(scripts/demo-token.sh digest)" go run ./cmd/factoryd -agent=fake -fake-risk=medium
# in another shell: submit a Work Order with risk_ceiling: medium, then decide it
make demo-create WO=my-workorder.json
scripts/demo-token.sh header | curl --noproxy '*' -H @- -XPOST http://127.0.0.1:8080/v1/workorders/wo-2026-000123/decision -d '{"approve":true,"by":"owner"}'
```

Submitting and deciding need a bearer token: the owner's, or the reviewer's for feature, refactor and bugfix at A0
through A2. `by` is the token's identity. `factoryd` holds only SHA-256 digests (`FACTORY_DECISION_OWNER_SHA256`,
`FACTORY_DECISION_REVIEWER_SHA256`). `make up-app`, `make up-otel`, `make run` and the console demo use the configured
owner digest, and otherwise generate a throwaway token for that stack, which `make down` removes. With your own digest,
keep the token in the macOS Keychain and pass `KEYCHAIN=<item>` to `make demo-create` or `make demo-sandbox`. Set your
own digest on any stack with real credentials. For `tmorais/software-factory`, a decision also needs the current
`head_sha` and, on approval, `proof_ref`. See the [token rule](docs/specs/320-decision-auth.md#contract) and
[decision evidence](docs/specs/69-decision-identity.md#contract).

## Architecture

### Hybrid development workflow

**`factoryd` defaults to `-agent=hybrid`** for both initial changes and Auto-Fix.
Each attempt runs inside the existing Temporal agent activity.

| Stage | Executor | Handoff |
|---|---|---|
| Plan | Claude via Strands, no tools | Work Order task → implementation plan |
| Implement | Local Qwen via Ollama | Plan and task → sandboxed edits in at most two model turns |
| Verify | Isolated ci-runner | Staged Git tree → receipt-bound check result |
| Review | Fresh Claude session, no tools | Task, plan, verified tree ID and changed lines → exact `APPROVE` required |
| Publish | factoryd | Check the commit tree, push the approved SHA, continue the existing playbook |

**Before running**, authorize sending task text, plans, patch metadata and changed lines to Anthropic. In
`deploy/local/.env`, configure GitHub authentication, `FACTORY_FRONTIER_API_KEY`
and `FACTORY_MODEL_PROVIDER=ollama`. Leave the legacy `ANTHROPIC_API_KEY` unset.
Run Ollama with `OLLAMA_NO_CLOUD=1` and pull the writer model with `make ollama-pull`.
Override `FACTORY_MODEL_ID` for the writer or `FACTORY_FRONTIER_MODEL_ID` for Claude.
Claude plans and reviews on `claude-opus-5-6` by default, which requires 30-day data retention; a zero-retention
organization can set `claude-opus-5-5`.
The writer asks Ollama for a 16,384-token context (`FACTORY_MODEL_CONTEXT_TOKENS`, prompt plus answer);
it must be larger than `FACTORY_MODEL_MAX_TOKENS`.
Use `make up-app` to start the services. For host deployments set `FRONTIER_URL`,
`AGENT_URL` and `CI_URL` to their respective Strands and CI endpoints.

Local Ollama tokens are priced at a nominal 2 USD (input) and 10 USD (output) per million, so they count against
`max_usd`; nothing is billed for them ([spec 222](docs/specs/222-nominal-local-token-price.md)).

A missing provider, failed verification, exhausted budget or blocked review stops publication.
There is no automatic fallback. `FACTORY_AGENT=http` selects the single-provider runner.
`FACTORY_AGENT=fake` runs the offline demo. Post-push CI, risk and landing still default
to simulations. Select `FACTORY_CI=container` for real post-push checks.
See [ADR-0026](docs/blueprint/decisions/ADR-0026-hybrid-routing.md).

#### Interactive workflow

Developers can opt into the [Orca pilot](docs/blueprint/platform/02-orca-hybrid-pilot.md)
in a disposable worktree. Frontier models handle decisions and review. A local model
edits the code. The operator runs the tests independently.

1. **Scope and plan.** Start with one task and its acceptance criteria. Ask Claude to
   resolve priorities or dependencies as needed. Use the spec directly for small tasks.
   For ambiguous or cross-cutting work, ask Codex in read-only mode to identify the
   base commit, allowed files, scenarios, checks and stop conditions.
2. **Implement locally.** OpenCode sends the task to Qwen 3.5 9B through Ollama on
   loopback. The [sample profile](tools/hybrid-pilot/opencode.jsonc) allows edits only
   to the Console timestamp test and caps the worker at two steps. Stop if the scope
   or budget runs out. Cloud fallback is disabled.
3. **Verify without a model.** Run `bash tools/hybrid-pilot/verify-console.sh` with
   dependencies cached. It checks syntax, runs the Console suite offline and verifies
   that the test file stayed unchanged. Record the base commit and hash the full diff
   separately from the file digest printed by the script.
4. **Review the patch.** Give a fresh read-only Claude session the plan, diff, patch
   digest and summarized results. Its verdict applies only to that patch. Repeat
   verification and review after edits.

The pilot stops before push. Delivery still requires the tracked issue, applicable
spec, CI, independent reviewer and proof described in [AGENTS.md](AGENTS.md).
Factory-mode Work Orders continue through Temporal and Strands as shown below.

### 1. System context (C4 level 1)

The diagrams follow the [C4 model](https://c4model.com): context, then containers (section 3), then components
(section 7). Dark blue is a person, blue is part of the factory, teal is stored data and grey is outside the
boundary being drawn.
A dashed outline means planned, not built.

AI-DLC owns the *why and what* (intent → approved plan). The factory owns the *how* (run agents, verify, land) and
never edits the plan. They meet only at the versioned Work Order ([ADR-0001](docs/blueprint/decisions/ADR-0001-aidlc-as-plan-contract.md)).

```mermaid
%%{init: {"flowchart": {"wrappingWidth": 300}}}%%
flowchart LR
    eng["<b>Engineer</b><br/>[Person]<br/>Submits Work Orders, watches runs"]:::person
    appr["<b>Owner or reviewer</b><br/>[Person or agent]<br/>Decides when policy needs a human"]:::person
    plan["<b>AI-DLC plan</b><br/>[External system]<br/>Approved spec, units,<br/>verification command"]:::ext
    signals["<b>Signals</b><br/>[Planned, P10-D04]<br/>CVE feed, flaky detector"]:::planned

    factory["<b>Software factory</b><br/>[Software system]<br/>Runs agents, verifies each change,<br/>scores risk, applies policy and lands"]:::box

    github["<b>GitHub</b><br/>[External system]<br/>Target repos, PRs,<br/>check runs, merges"]:::ext
    models["<b>Model providers</b><br/>[External system]<br/>Ollama on the host,<br/>Anthropic API"]:::ext

    plan -- "spec to compile" --> eng
    eng -- "Work Order v0<br/>[JSON over HTTP]" --> factory
    appr -- "approve or reject<br/>[JSON over HTTP]" --> factory
    signals -. "Work Order v0" .-> factory
    factory -- "branch, PR, checks, squash-merge<br/>[git and REST over HTTPS]" --> github
    factory -- "plan, edit, review<br/>[HTTP(S)]" --> models
    classDef person fill:#0b3d70,stroke:#7fb2e5,color:#ffffff
    classDef box fill:#1160b0,stroke:#9cc7f0,color:#ffffff
    classDef store fill:#0b5c6b,stroke:#7fcfdd,color:#ffffff
    classDef ext fill:#56616f,stroke:#b4bdc8,color:#ffffff
    classDef planned fill:#56616f,stroke:#ffffff,color:#ffffff,stroke-dasharray:5 4
```

### 2. Profiles: same ports, two sets of adapters

Everything external sits behind a Go interface in [`internal/playbook/activities.go`](internal/playbook/activities.go).
The workflow never knows which adapter it talks to.

```mermaid
flowchart TB
    wf["Playbook workflow"] --> P{"Ports"}
    P --> Kill["Kill switch"]
    P --> Agent["AgentRunner"]
    P --> CI["CI"]
    P --> Risk["RiskScorer"]
    P --> Gate["PolicyGate"]
    P --> Lander["Lander"]
    P --> Audit["AuditSink"]
    P --> Store["workorder.Store"]

    Kill -.- k1["flagd (all profiles)"]
    Agent -.- a1["fake | local: agenthttp (hybrid / http) | aws: AgentCore Runtime"]
    CI -.- c1["fake | local: cicontainer → ci-runner + GitHub checks | aws: Buildkite"]
    Risk -.- r1["fake | local: rules scorer | aws: risk service"]
    Gate -.- g1["legacy (Go) | local: cedar-go (policies/*.cedar) | aws: Verified Permissions"]
    Lander -.- l1["fake | local: factory serial queue (PG lock) | aws: native GitHub queue (GHEC)"]
    Audit -.- au1["fake (log) | local: PG hash-chained table | aws: Firehose → S3 Object Lock"]
    Store -.- s1["memory | local: Postgres (pgx) | aws: DynamoDB"]
```

| Concern | `local` (Docker, no AWS) | `aws` (production) |
|---|---|---|
| Orchestration | Temporal dev server (`temporaldata` SQLite volume) | Temporal on EKS + Aurora ([ADR-0007](docs/blueprint/decisions/ADR-0007-temporal-durable-orchestration.md)) |
| Agents | Strands in Docker (`hybrid` default, or `http`) | Strands on AgentCore Runtime microVMs ([ADR-0006](docs/blueprint/decisions/ADR-0006-hybrid-substrate-by-plane.md), [ADR-0010](docs/blueprint/decisions/ADR-0010-strands-agents-for-factory-mode.md)) |
| Models | Explicit & fail-closed: `ollama` (default `qwen3.8:27b`), `anthropic`, or `bedrock` | AgentCore Gateway + Bedrock, LiteLLM for others ([ADR-0009](docs/blueprint/decisions/ADR-0009-split-model-gateway.md)) |
| CI | `ci-runner` (or `ci-runner-selfhost`) + GitHub check runs | Buildkite on EKS ([ADR-0011](docs/blueprint/decisions/ADR-0011-buildkite-on-eks-with-bazel.md)) |
| Policy gate | In-process `cedar-go` over `policies/landing.cedar` ([ADR-0018](docs/blueprint/decisions/ADR-0018-cedar-go-in-process-policy-gate.md)) | Verified Permissions / AgentCore Policy (same `.cedar` files) |
| Merge | Factory serial queue (`internal/lander`, PG advisory lock) | Factory queue; native queue adapter on GHEC ([ADR-0008](docs/blueprint/decisions/ADR-0008-github-enterprise-and-merge-queue.md)) |
| Dashboard | Factory Console on `:8088` ([ADR-0015](docs/blueprint/decisions/ADR-0015-factory-console-and-run-read-model.md), [ADR-0023](docs/blueprint/decisions/ADR-0023-console-v1-stack.md)) | Same Factory Console web app on EKS behind SSO, same read API |
| Telemetry | Opt-in OTel Collector + Jaeger + Prometheus (`/metrics`, [ADR-0019](docs/blueprint/decisions/ADR-0019-opentelemetry-collector-and-jaeger-local.md)) | Managed OTel pipeline |
| Infra | `docker compose` | CDK ([ADR-0013](docs/blueprint/decisions/ADR-0013-iac-tool.md)) |

Details: [`00-build-stack.md`](docs/blueprint/platform/00-build-stack.md) (`aws`) and
[`01-local-profile.md`](docs/blueprint/platform/01-local-profile.md) (`local`).

### 3. Containers (C4 level 2) and trust boundaries

`make up-app` starts these containers. Solid arrows point from the caller to the callee. `factoryd`,
the agents, `ci-runner` and `console` sit only on internal networks. Their ways out are the three egress proxies, and the
way in to the API, agent and Console is `host-edge` ([ADR-0020](docs/blueprint/decisions/ADR-0020-egress-allow-list-proxy-local.md)).

```mermaid
%%{init: {"flowchart": {"wrappingWidth": 300}}}%%
flowchart TB
    user["<b>Engineer, owner or reviewer</b><br/>[Person or agent]"]:::person

    subgraph sys["Software factory, local profile (deploy/local)"]
        edge["<b>host-edge</b><br/>[Container: socat]<br/>Loopback relay :8080, :8088, :8090"]:::box
        console["<b>console</b><br/>[Container: TypeScript, Caddy]<br/>Read-only dashboard, GET only"]:::box
        factoryd["<b>factoryd</b><br/>[Container: Go]<br/>Factory API and Temporal worker"]:::box

        subgraph state["Orchestration and state"]
            temporal["<b>temporal</b><br/>[Container: Temporal dev server]<br/>Durable workflows, SQLite volume"]:::store
            flagd["<b>flagd</b><br/>[Container: OpenFeature]<br/>Kill switches"]:::box
            pg["<b>postgres</b><br/>[Container: PostgreSQL 17]<br/>Work Orders, audit chain, landing lock"]:::store
            gitdata[("<b>gitdata</b><br/>[Volume]<br/>Git metadata, factoryd only")]:::store
        end

        subgraph exec["Execution"]
            frontier["<b>frontier</b><br/>[Container: Python, Strands]<br/>Plan and review, no tools"]:::box
            agent["<b>agent-upgrader</b><br/>[Container: Python, Strands]<br/>Edits the work tree"]:::box
            ci["<b>ci-runner</b><br/>[Container: Python]<br/>Runs the verification command,<br/>no secrets, no route out"]:::box
            workspace[("<b>workspace</b><br/>[Volume]<br/>Agent work trees")]:::store
            citree[("<b>citree</b><br/>[Volume]<br/>Trees under test")]:::store
        end

        subgraph egress["Egress proxies (Squid, deny by default)"]
            egf["<b>egress-factoryd</b><br/>GitHub by default"]:::box
            egr["<b>egress-frontier</b><br/>Anthropic only"]:::box
            ega["<b>egress-agent</b><br/>Model endpoint by default"]:::box
        end
    end

    github["<b>GitHub</b><br/>[External system]"]:::ext
    anthropic["<b>Anthropic API</b><br/>[External system]"]:::ext
    ollama["<b>Ollama</b><br/>[Host process :11434]"]:::ext

    user -- "HTTP on 127.0.0.1" --> edge
    edge --> console
    edge --> factoryd
    edge -- ":8090" --> agent
    console -- "GET /v1, SSE" --> factoryd
    factoryd -- "gRPC" --> temporal
    factoryd -- "gRPC" --> flagd
    factoryd -- "SQL" --> pg
    factoryd --- gitdata
    factoryd -- "POST /invocations" --> frontier
    factoryd -- "POST /invocations" --> agent
    factoryd -- "POST /invocations" --> ci
    factoryd --- workspace
    factoryd --- citree
    agent --- workspace
    ci --- citree
    factoryd --> egf
    frontier --> egr
    agent --> ega
    egf --> github
    egr --> anthropic
    ega --> ollama
    ega -. "if provider is anthropic" .-> anthropic
    style sys fill:none,stroke:#8a96a3
    style state fill:none,stroke:#8a96a3
    style exec fill:none,stroke:#8a96a3
    style egress fill:none,stroke:#8a96a3
    classDef person fill:#0b3d70,stroke:#7fb2e5,color:#ffffff
    classDef box fill:#1160b0,stroke:#9cc7f0,color:#ffffff
    classDef store fill:#0b5c6b,stroke:#7fcfdd,color:#ffffff
    classDef ext fill:#56616f,stroke:#b4bdc8,color:#ffffff
    classDef planned fill:#56616f,stroke:#ffffff,color:#ffffff,stroke-dasharray:5 4
```

The volumes are trust boundaries: the agent writes `workspace`, and only `factoryd` can see `gitdata` and the GitHub
credential.

`frontier` is used only in the default `hybrid` mode. `FACTORY_AGENT=http` sends the whole task to `agent-upgrader`.
The optional `otel` profile adds a collector and Jaeger (table below); they are left out of the diagram.

| Container | Image | Can see | Cannot see |
|---|---|---|---|
| `factoryd` | `deploy/docker/factoryd.Dockerfile` (Go, Alpine + git) | GitHub App key / token, `workspace`, `citree`, `gitdata`, Postgres | Model keys |
| `agent-upgrader` | `deploy/docker/agent.Dockerfile` target `agent` (or `agent-selfhost` with Go + offline cache for `make verify`) | Local/writer model settings, `workspace` | GitHub token, git metadata, CI tree, Postgres |
| `frontier` | `software-factory/frontier:local` | Tool-free frontier model key (`FACTORY_FRONTIER_API_KEY`) for hybrid plan/review | Workspaces, git metadata, GitHub token, Postgres |
| `ci-runner` | `agent.Dockerfile` target `ci-runner` (or `ci-runner-selfhost` with Go + offline cache for `make verify`) | `citree` only | Any secret, the internet, the agent |
| `console` | `deploy/docker/console.Dockerfile` | `factoryd` read API over `console-net` | Secrets, Postgres, GitHub, agents |
| `temporal`, `flagd` | upstream images | `temporaldata` SQLite volume, `deploy/flags` | — |
| `postgres` | `postgres:17-alpine` (`pgdata` volume) | — | Reachable only from `factoryd` and host loopback (`FACTORY_PG_PORT`, default `5432`) |
| `egress-agent`, `egress-factoryd`, `egress-frontier` | `deploy/docker/egress.Dockerfile` (Squid, deny by default) | Only allowed exit for each container (model endpoint, GitHub API, frontier endpoint); `make egress-check` proves it ([ADR-0020](docs/blueprint/decisions/ADR-0020-egress-allow-list-proxy-local.md)) | Any other host |
| `host-edge` | same image, socat relay | Publishes `127.0.0.1:8080` (`factoryd`), `:8090` (`agent`), `:${FACTORY_CONSOLE_PORT:-8088}` (`console`) | — |
| `otel-collector`, `jaeger`, `host-edge-otel` *(optional `otel` profile)* | upstream images + socat relay | Publishes `127.0.0.1:4317` / `:4318` (OTLP), `:8889` (Prometheus metrics), `:16686` (Jaeger UI) | — |

### 4. One Work Order, end to end

The playbook is [`internal/playbook/workflow.go`](internal/playbook/workflow.go). The kill switch is checked before
every step that changes the world, and the budget after every step that spends tokens.

```mermaid
sequenceDiagram
    autonumber
    actor Req as Requester
    participant API as Factory API
    participant WF as Playbook (Temporal)
    participant KS as Kill switch (flagd)
    participant AG as Agent runner
    participant GH as GitHub
    participant CI as CI
    participant RK as Risk
    participant PG as PolicyGate
    participant LD as Lander

    Req->>API: POST /v1/workorders (validate schema + charter)
    API->>WF: start workflow (id = Work Order id)
    API-->>Req: 202 accepted
    WF->>KS: killed("agent") + self-hosting flag?
    WF->>AG: RunAgent(Work Order)
    AG->>GH: fresh tree → agent edits → commit → push factory/<id> → open PR
    AG-->>WF: branch, head SHA, PR, cost
    Note over WF: budget check (failed attempts also charged, A0 stops as shadow-completed)
    loop until checks pass or max Auto-Fix attempts
        WF->>CI: RunChecks(exact head SHA)
        CI-->>WF: passed / failures + output tail
        opt checks failed and autonomy ≥ A2
            WF->>KS: killed("auto-fix")?
            WF->>AG: AutoFix(failures, output)
            AG->>GH: commit + push on the same branch
        end
    end
    WF->>RK: ScoreRisk(head SHA)
    WF->>PG: EvaluateGate(Work Order, risk, diff facts)
    alt deny (forbid rule fired)
        WF-->>Req: status rejected (no human override)
    else allow-land (green lane: A3+, risk low within ceilings)
        Note over WF: approver = policy
    else require-human (default / gate error)
        WF-->>Req: status awaiting-human
        Req->>API: POST /v1/workorders/{id}/decision
        API->>WF: signal human-decision
    end
    WF->>KS: killed("land")?
    WF->>LD: Land(PR, pinned SHA), re-verifies if update-branch moved head
    Note over WF,LD: red head after update-branch loops back to Auto-Fix (same budget/attempts)
    WF-->>API: status landed (every step emits an audit event, EmitAudit retries until persisted)
```

### 5. Work Order status

Statuses come from [`internal/workorder/workorder.go`](internal/workorder/workorder.go); transitions below are the
ones the API and workflow actually make.

```mermaid
stateDiagram-v2
    [*] --> accepted: POST /v1/workorders
    accepted --> failed: workflow could not start
    accepted --> running: workflow starts
    running --> halted: kill switch or budget exceeded
    running --> failed: agent, checks, risk or landing error
    running --> shadow: autonomy A0
    running --> awaiting: not green-lane eligible
    awaiting --> running: approved
    awaiting --> rejected: rejected or gate timeout (72h)
    running --> landed: merged at pinned SHA
    state "shadow-completed" as shadow
    state "awaiting-human" as awaiting
    landed --> [*]
    failed --> [*]
    halted --> [*]
    rejected --> [*]
    shadow --> [*]
```

### 6. Autonomy and the charter

Each work class has a ceiling in [`internal/workorder/charter.go`](internal/workorder/charter.go) (the only place
ceilings live; raising one needs Council approval). A Work Order's `autonomy_level` must sit at or below it.

| Level | Meaning | What the playbook does |
|---|---|---|
| A0 Shadow | Agent works, nothing is proposed | Pushes `shadow/<id>`, no PR, stops |
| A1 Suggest | PR opened, human reviews and lands | No Auto-Fix; human gate |
| A2 Supervised | Self-heals CI, human approves | Auto-Fix on; human gate |
| A3 Green lane | Lands through the policy gate | Auto-Fix on; lands without a human if risk is low |
| A4 Lights-out | Signal to verified deploy | As A3, plus deploy (not built) |

| Work class | Ceiling |
|---|---|
| `feature`, `refactor` | A2 (go through AI-DLC human gates, [ADR-0003](docs/blueprint/decisions/ADR-0003-policy-gates-for-lights-out.md)) |
| `bugfix` | A3 |
| `dependency-upgrade`, `cve-patch`, `flaky-test`, `migration` | A4 |

### 7. Components (C4 level 3) and code map

`factoryd` is one binary with two roles: the Factory API and the Temporal worker. The first diagram shows how a request
reaches the playbook. The second shows the adapters that the playbook calls through its ports.
[`cmd/factoryd`](cmd/factoryd/main.go) wires all of it and picks each adapter from flags.

**factoryd: request and control path**

```mermaid
%%{init: {"flowchart": {"wrappingWidth": 300}}}%%
flowchart LR
    client["<b>Engineer, owner or reviewer</b><br/>[Person or agent]"]:::person
    console["<b>console</b><br/>[Container]"]:::ext

    subgraph fd["factoryd [Container: Go]"]
        api["<b>Factory API</b><br/>[internal/api]<br/>Validate, admit, decide,<br/>read model, SSE"]:::box
        contract["<b>Work Order</b><br/>[internal/workorder]<br/>Types, validation, charter ceilings"]:::box
        selfrt["<b>Self-hosting check</b><br/>[internal/selfruntime]<br/>Confirms the agent's local model"]:::box
        queue["<b>Queue view</b><br/>[internal/queueview]<br/>Landing queue of this process"]:::box
        wf["<b>Playbook</b><br/>[internal/playbook]<br/>Workflow, activities, ports"]:::box
        pgstore["<b>Work Order store</b><br/>[workorder/pgstore]"]:::box
        pgaudit["<b>Audit sink</b><br/>[audit/pgaudit]<br/>SHA-256 hash chain"]:::box
    end

    temporal["<b>temporal</b><br/>[Container]"]:::ext
    agent["<b>agent-upgrader</b><br/>[Container]"]:::ext
    pg[("<b>postgres</b><br/>[Container]")]:::store

    client -- "create, decide, read" --> api
    console -- "read, stream" --> api
    api -- "validate" --> contract
    api -- "self target only" --> selfrt
    selfrt -- "GET /ping" --> agent
    api --> queue
    api -- "start, signal, query" --> temporal
    temporal -- "workflow and activity tasks" --> wf
    api --> pgstore
    api -- "timeline, denied decisions" --> pgaudit
    wf -- "status" --> pgstore
    wf -- "every step" --> pgaudit
    pgstore --> pg
    pgaudit --> pg
    style fd fill:none,stroke:#8a96a3
    classDef person fill:#0b3d70,stroke:#7fb2e5,color:#ffffff
    classDef box fill:#1160b0,stroke:#9cc7f0,color:#ffffff
    classDef store fill:#0b5c6b,stroke:#7fcfdd,color:#ffffff
    classDef ext fill:#56616f,stroke:#b4bdc8,color:#ffffff
    classDef planned fill:#56616f,stroke:#ffffff,color:#ffffff,stroke-dasharray:5 4
```

**factoryd: playbook adapters**

```mermaid
%%{init: {"flowchart": {"wrappingWidth": 300}}}%%
flowchart LR
    subgraph fd["factoryd [Container: Go]"]
        wf["<b>Playbook</b><br/>[internal/playbook]"]:::box
        agenthttp["<b>Agent runner</b><br/>[internal/agenthttp]<br/>Plan, implement, verify,<br/>review, pre-push checks"]:::box
        cic["<b>Container CI</b><br/>[internal/cicontainer]<br/>Exact tree or commit"]:::box
        risk["<b>Risk rules</b><br/>[internal/risk/rules]<br/>Diff size, paths, tests"]:::box
        cedar["<b>Policy gate</b><br/>[internal/policy/cedar]<br/>policies/landing.cedar, in process"]:::box
        lander["<b>Lander</b><br/>[internal/lander]<br/>One landing at a time per repo"]:::box
        kill["<b>Kill switch</b><br/>[internal/killswitch]<br/>Fails closed"]:::box
        forge["<b>Forge</b><br/>[internal/forge]<br/>Git wrapper, GitHub client,<br/>App tokens"]:::box
    end

    workers["<b>agent-upgrader, frontier</b><br/>[Containers]"]:::ext
    ci["<b>ci-runner</b><br/>[Container]"]:::ext
    pg[("<b>postgres</b><br/>[Container]")]:::store
    github["<b>GitHub</b><br/>[External, through egress-factoryd]"]:::ext
    flagd["<b>flagd</b><br/>[Container]"]:::ext

    wf -- "1 run, Auto-Fix" --> agenthttp
    wf -- "2 checks" --> cic
    wf -- "3 score" --> risk
    wf -- "4 decide" --> cedar
    wf -- "5 land" --> lander
    wf -- "before each<br/>world-changing step" --> kill
    agenthttp --> workers
    agenthttp -- "hybrid: verify before push" --> cic
    agenthttp -- "before push and PR" --> kill
    lander -- "re-verify a moved head" --> cic
    lander -- "before update and merge" --> kill
    lander -- "advisory lock" --> pg
    cic --> ci
    agenthttp --> forge
    cic --> forge
    risk --> forge
    lander --> forge
    forge --> github
    kill --> flagd
    style fd fill:none,stroke:#8a96a3
    classDef person fill:#0b3d70,stroke:#7fb2e5,color:#ffffff
    classDef box fill:#1160b0,stroke:#9cc7f0,color:#ffffff
    classDef store fill:#0b5c6b,stroke:#7fcfdd,color:#ffffff
    classDef ext fill:#56616f,stroke:#b4bdc8,color:#ffffff
    classDef planned fill:#56616f,stroke:#ffffff,color:#ffffff,stroke-dasharray:5 4
```

**Agent and CI images** ([`agents/`](agents/src/factory_agents/), one Python package, three roles)

```mermaid
%%{init: {"flowchart": {"wrappingWidth": 300}}}%%
flowchart LR
    factoryd["<b>factoryd</b><br/>[Container]"]:::ext

    subgraph py["agents/ [Python package]"]
        http["<b>HTTP runtime</b><br/>[kit/http_runtime]<br/>/ping, /invocations"]:::box
        impl["<b>Implementer and frontier handler</b><br/>[dependency_upgrader]<br/>Goal per work class, plan, review"]:::box
        cih["<b>CI handler</b><br/>[ci]<br/>ci-runner only"]:::box
        budget["<b>Budget guard</b><br/>[kit/budget]<br/>Prices tokens against max_usd"]:::box
        mods["<b>Model factory</b><br/>[kit/models]<br/>Explicit provider or refuse"]:::box
        ws["<b>Workspace sandbox</b><br/>[kit/workspace]<br/>Path rules, fixed verification command"]:::box
    end

    llm["<b>Model endpoint</b><br/>[External, through an egress proxy]"]:::ext
    vol[("<b>workspace or citree</b><br/>[Volume]")]:::store

    factoryd --> http
    http --> impl
    http --> cih
    impl --> budget
    impl --> mods
    impl --> ws
    cih --> ws
    mods --> llm
    ws --> vol
    style py fill:none,stroke:#8a96a3
    classDef person fill:#0b3d70,stroke:#7fb2e5,color:#ffffff
    classDef box fill:#1160b0,stroke:#9cc7f0,color:#ffffff
    classDef store fill:#0b5c6b,stroke:#7fcfdd,color:#ffffff
    classDef ext fill:#56616f,stroke:#b4bdc8,color:#ffffff
    classDef planned fill:#56616f,stroke:#ffffff,color:#ffffff,stroke-dasharray:5 4
```

| Path | What |
|---|---|
| `contracts/workorder/v0/` | Work Order JSON Schema; `TestSchemaMatchesGoTypes` fails on drift |
| `cmd/factoryd/` | Main binary: Factory API + Temporal worker + adapter wiring (`hybrid`, GitHub App auth, self-profile checks) |
| `cmd/wocompile/` | Compiles an approved spec (`docs/specs/`) + GitHub issue into a Work Order (`make wo-from-spec`) |
| `cmd/auditverify/` | Walks the entire Postgres `audit_events` hash chain and exits non-zero on tamper (`make audit-verify`) |
| `internal/workorder/` | Go types, charter ceilings (`charter.go`), validation, memory store, shared `storetest/` contract suite |
| `internal/workorder/pgstore/` | Postgres Work Order store (`pgx` v5, embedded migrations, self-hosting slot lock) |
| `internal/playbook/` | Temporal workflow (versioned with `workflow.GetVersion`), activities, `Ports` interfaces; `fakes/` for every port |
| `internal/api/` | Factory API v1, read model, SSE `/v1/events`, decision auth (`DecisionAuth`), self-hosting admission, Temporal runner |
| `internal/killswitch/` | OpenFeature/flagd kill switch (global, per-class, per-repo self-hosting; fail-closed) |
| `internal/agenthttp/` | Real agent runner (`hybrid` tree-binding plan/implement/verify/review + `http` single-provider), pre-push checks |
| `internal/cicontainer/` | Container CI: exact-SHA checkout, `ci-runner`, GitHub check runs |
| `internal/risk/rules/` | Deterministic GitHub compare diff risk scorer (size, sensitive/forbidden paths, test deltas) |
| `internal/policy/cedar/` & `policies/` | Embedded `landing.cedar` (+ schema) evaluated in process via `cedar-go` |
| `internal/lander/` | Serial per-repo merge queue (PG advisory lock or mutex), update-branch re-verify, pinned squash-merge |
| `internal/audit/pgaudit/` | Append-only, UTC-canonicalized SHA-256 hash-chained Postgres audit sink |
| `internal/queueview/` | Read-only landing queue tracker exposed at `GET /v1/queue` |
| `internal/telemetry/` | Opt-in OTel tracing, metrics, and Prometheus `/metrics` handler |
| `internal/wocompile/` | Spec + issue → Work Order compiler logic and default self-repo policy config |
| `internal/selfruntime/` | Verifies local agent `/ping` reports pinned `anthropic/claude-sonnet-5-6` through `http://model-gateway:8088` before self-hosting admission |
| `internal/forge/` | Shared git safety wrapper, GitHub REST client, App JWT `TokenSource`, activity heartbeat |
| `internal/archtest/` | Architecture fitness test blocking transitive `aws-sdk-go-v2` imports outside `aws` packages |
| `agents/src/factory_agents/` | `dependency_upgrader` (Strands agent), `ci` (stdlib CI runner), `kit/` (workspace sandbox, budget, explicit models, telemetry) |
| `console/` | Factory Console v1: TypeScript web components, zero bundler/runtime dependencies (`make test-console`) |
| `deploy/` | `local/` Compose stack + overlays (`github-app`, `selfhost`), `docker/` images, `flags/` flagd definitions |
| `test/e2e/` | Separate Go module: real in-process Temporal server + Compose restart recovery (`make test-temporal-restart`) |
| `docs/specs/` | Feature specs with scenario IDs `S<issue>-<n>` referenced by tests ([ADR-0024](docs/blueprint/decisions/ADR-0024-spec-driven-features-and-proof-of-work.md)) |
| `docs/proofs/` & `docs/diary/` | Reviewer-written sanitized proof bundles (`pr-<N>/PROOF.md`) and verification lessons |
| `docs/blueprint/` | 15 pillars, 27 ADRs, platform docs (`00-build-stack.md`, `01-local-profile.md`, `02-orca-hybrid-pilot.md`), roadmap |

## Self-hosting & contributing

- **When the factory builds itself** (`target.repo == tmorais/software-factory`, [ADR-0025](docs/blueprint/decisions/ADR-0025-self-hosting-factory-builds-itself.md)):
  admission fails closed unless `factoryd` runs with `-agent=http` (not `hybrid`), pinned `anthropic/claude-sonnet-5-6`
  through the model gateway (re-verified via `/ping` at admission), `-ci=container`, `-risk=rules`, `-lander=github`, `-policy=cedar`,
  `-store=postgres`, `-audit=postgres`, GitHub App auth, and OTLP configured. Self Work Orders allow only `feature`,
  `refactor` or `bugfix` at **exactly `A2`**, `verification_command: "make verify"`, and require separate `owner` and
  `reviewer` bearer token digests for approval.
- **Process rules for every PR** live in [`AGENTS.md`](AGENTS.md):
  - Linked GitHub issue on the project board (`Closes #N` in PR body; CI `work-item` job enforces it).
  - Feature/behaviour changes include a spec in `docs/specs/<issue>-<slug>.md` (`Spec:` in PR body; tests cite `S<issue>-<n>`).
  - Independent reviewer verifies tests locally (including Postgres, e2e, and race checks where relevant) and records
    sanitized evidence under `docs/proofs/pr-<N>/`.
  - Run `make verify` (lint + Go unit + Python unit, offline), `make test-e2e`, and `make test-console` before opening a PR.
  - Before changing architecture or adding a new technology, add an ADR in `docs/blueprint/decisions/` and run
    `python3 docs/blueprint/scripts/build_decision_log.py`.

## Where to start reading

1. This README, then [`AGENTS.md`](AGENTS.md): the invariants tests guard (contract first, kill switch fails closed,
   budget after every step, workflow determinism, agents never weaken tests, AWS optional).
2. [`docs/blueprint/00-foundations/`](docs/blueprint/00-foundations/) for the *why*, then
   [ADR-0001](docs/blueprint/decisions/ADR-0001-aidlc-as-plan-contract.md) (Work Order),
   [ADR-0014](docs/blueprint/decisions/ADR-0014-local-first-aws-optional.md) (local-first profiles),
   [ADR-0025](docs/blueprint/decisions/ADR-0025-self-hosting-factory-builds-itself.md) (self-hosting) and
   [ADR-0026](docs/blueprint/decisions/ADR-0026-hybrid-routing.md) (hybrid routing).
3. Code, in this order: [`workorder.go`](internal/workorder/workorder.go) →
   [`charter.go`](internal/workorder/charter.go) → [`activities.go`](internal/playbook/activities.go) (ports) →
   [`workflow.go`](internal/playbook/workflow.go) (durable state machine) →
   [`hybrid.go`](internal/agenthttp/hybrid.go) & [`lander.go`](internal/lander/lander.go) (sharpest operational paths) →
   [`landing.cedar`](policies/landing.cedar) & [`gate.go`](internal/policy/cedar/gate.go) (policy enforcement) →
   [`cmd/factoryd/main.go`](cmd/factoryd/main.go) (composition root).
4. Run it with zero credentials: `make demo-console-start` (then `make demo-console`), or `FACTORY_AGENT=fake make up-app demo-create demo-get`,
   and open the Console at http://127.0.0.1:8088 and Temporal UI at http://127.0.0.1:8233.
5. Check [`01-local-profile.md`](docs/blueprint/platform/01-local-profile.md) for deep dives on each local adapter, and
   [`00-build-stack.md`](docs/blueprint/platform/00-build-stack.md) for the target AWS architecture.

## Glossary

| Term | Meaning |
|---|---|
| **Work Order** | The versioned contract (`contracts/workorder/v0`) saying what to change, where, how to verify it, and the limits (autonomy, risk ceiling, forbidden paths, budget) |
| **Playbook** | The Temporal workflow that runs one Work Order through agent → checks → risk → gate → land |
| **Port / adapter** | A Go interface the playbook calls (port) and its implementation: fake, local or aws (adapter) |
| **Profile** | `local` (Docker, open source, no AWS) or `aws` (production); same ports, different adapters |
| **Autonomy A0–A4** | How far a Work Order may go without a human (P15 charter) |
| **Charter ceiling** | The highest autonomy a work class may ever get, in `charter.go` |
| **Green lane** | Landing without a human: autonomy ≥ A3 and assessed risk `low` within the ceiling |
| **Auto-Fix** | The agent's retry on its own branch when checks fail, given the failing output |
| **Kill switch** | flagd flags checked before every world-changing step; unreachable flagd counts as "killed" |
| **Verification command** | The command in the Work Order that defines "done"; agents and CI run it, nobody may change it |
| **Factory Console** | Standalone read-only dashboard over the run read model in both profiles ([ADR-0015](docs/blueprint/decisions/ADR-0015-factory-console-and-run-read-model.md)) |

## Next slices

The local profile (steps 1–14 in [`01-local-profile.md`](docs/blueprint/platform/01-local-profile.md)) is complete.
Remaining work focuses on self-hosting maturation and the production AWS profile:
1. Self-hosting milestones and operational hardening ([ADR-0025](docs/blueprint/decisions/ADR-0025-self-hosting-factory-builds-itself.md), specs `109–162`).
2. `aws` profile: [ADR-0013](docs/blueprint/decisions/ADR-0013-iac-tool.md) IaC → `factory-control`, EKS, Aurora,
   Temporal; AgentCore Runtime adapter; Buildkite CI adapter; Firehose → S3 Object Lock audit; DynamoDB store;
   Verified Permissions over the same `policies/*.cedar`; split model gateway ([ADR-0009](docs/blueprint/decisions/ADR-0009-split-model-gateway.md)).
