# software-factory

A software factory: AI agents make code changes, and the factory decides whether each change is safe to land.
It follows Uber-style verification loops (agent → PR loop with Auto-Fix → risk → policy gate → land) behind an
AI-DLC plan contract, the **Work Order**. Production targets AWS; the whole loop also runs locally on Docker with no
AWS account ([ADR-0014](docs/blueprint/decisions/ADR-0014-local-first-aws-optional.md)).

The design lives in [`docs/blueprint/`](docs/blueprint/README.md): 15 pillars, 15 ADRs and a generated decision log.
Rules for anyone (human or agent) changing code are in [`AGENTS.md`](AGENTS.md).

- [Status](#status-w0-walking-skeleton)
- [Quick start](#quick-start)
- [Architecture](#architecture)
  - [Hybrid development workflow](#hybrid-development-workflow)
- [Where to start reading](#where-to-start-reading)
- [Glossary](#glossary)
- [Next slices](#next-slices)

## Status: W0 walking skeleton

| Piece | State |
|---|---|
| Work Order v0 contract (schema + Go + charter rules) | Built, tested, drift-guarded |
| Playbook workflow on Temporal (kill switch, Auto-Fix, budget, green lane / human gate, land) | Built, tested (unit + real Temporal e2e) |
| Factory API v1 (`POST /v1/workorders`, `GET /v1/workorders/{id}`, `POST …/decision`, `:validate`) | Built, tested |
| Kill switch on OpenFeature + flagd (fail-closed) | Built, tested against real flagd |
| Strands agent kit + dependency-upgrade agent (local HTTP + AgentCore entrypoints, container image) | Built, tested without model calls; smoke-tested on Ollama |
| Model provider config (Anthropic API / Ollama / Bedrock, fail-closed) | Built, tested |
| Real agent runner (local): clone → Strands agent → push → PR (`factoryd -agent=http`) | Built; live run opened tmorais/factory-sandbox#1 |
| Container CI (local): exact-SHA checkout, `verification_command` in `ci-runner`, GitHub check runs (`factoryd -ci=container`) | Built; live run: an Auto-Fix round healed a failing check (tmorais/factory-sandbox#2) |
| Postgres Work Order store (local): one contract suite with the memory store (`factoryd -store=postgres`, on in `make up-app`) | Built; records survive factoryd restarts |
| Audit sink (local): append-only, hash-chained Postgres table (`factoryd -audit=postgres`, on in `make up-app`) | Built; `make demo-audit` shows a Work Order's chain, `make audit-verify` checks it |
| Factory Console (dashboard for Work Orders, workflows, agent runs) | [Local Console](http://127.0.0.1:8088/), step 14 complete, [ADR-0015](docs/blueprint/decisions/ADR-0015-factory-console-and-run-read-model.md) |
| Merge queue, risk service, policy (Cedar), telemetry | **Fakes** (local-profile steps 6, 9–11) |
| `aws` adapters: AgentCore Runtime, Buildkite, Firehose audit, DynamoDB | Not started |
| IaC / AWS accounts | Not started ([ADR-0013](docs/blueprint/decisions/ADR-0013-iac-tool.md) Proposed, `aws` profile only) |

## Quick start

Prereqs: Go 1.26+, Python 3.12+, Docker, `jq`; hybrid runs require Ollama, Anthropic and GitHub access.
`make doctor` checks them (read-only); `make setup` creates `agents/.venv`, `deploy/local/.env` and pulls images.

```bash
make doctor setup               # check the machine, one-time local setup
make test test-e2e              # everything green before you touch anything
make up                         # Temporal dev server (UI on :8233) + flagd + Postgres
FACTORY_AGENT=fake make run     # Factory API on :8080 + playbook worker, fakes for external systems
# or, all in containers: FACTORY_AGENT=fake make up-app   (factoryd :8080, agent :8090/ping, ci-runner, egress proxies; stop `make run` first; `make egress-check` proves the egress allow-list)
# optional telemetry: FACTORY_AGENT=fake make up-otel   (adds OTel Collector + Jaeger UI on :16686; `make jaeger` opens it, ADR-0019)
make demo-create                # submit examples/workorders/dependency-upgrade.json
make demo-get                   # Work Order + live workflow state
make down                       # stop everything
```

Real run against a sandbox repo (uses hybrid by default with `FACTORY_CI=container` and GitHub App credentials (or `GITHUB_TOKEN`) in
`deploy/local/.env`; add `FACTORY_RISK=rules` for the rules-only risk scorer, `FACTORY_POLICY=cedar` for the Cedar policy gate, `FACTORY_LANDER=github` for the real squash-merge queue (merges the sandbox PR for real); see [`01-local-profile.md`](docs/blueprint/platform/01-local-profile.md)):
`make up-app && make demo-sandbox && make demo-get`.

Flip the kill switch: set `defaultVariant` to `"on"` for `factory-kill-global` in
`deploy/flags/factory-flags.flagd.json` (flagd hot-reloads), then submit a new Work Order.

Human gate demo: `go run ./cmd/factoryd -agent=fake -fake-risk=medium`, submit a Work Order with `risk_ceiling: medium`, then:

```bash
curl -XPOST localhost:8080/v1/workorders/wo-2026-000123/decision -d '{"approve":true,"by":"thiago"}'
```

The demo uses an external target. For self-hosted decisions, factoryd requires a separate
bearer credential per principal, the current head SHA and proof digest on approval.
Both identities default to disabled. See [decision setup and trust boundaries](docs/specs/69-decision-identity.md#contract).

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
Use `make up-app` to start the services. For host deployments set `FRONTIER_URL`,
`AGENT_URL` and `CI_URL` to their respective Strands and CI endpoints.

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

### 1. The big picture: two layers, one contract

AI-DLC owns the *why and what* (intent → approved plan). The factory owns the *how* (run agents, verify, land) and
never edits the plan. They meet only at the versioned Work Order ([ADR-0001](docs/blueprint/decisions/ADR-0001-aidlc-as-plan-contract.md)).
Chartered work classes (dependency upgrades, CVE patches, flaky tests) can also arrive from signals without a human plan.

```mermaid
flowchart LR
    subgraph plan["Plan layer (AI-DLC)"]
        intent["Intent"] --> approved["Approved plan<br/>units, contracts, verification command"]
    end
    signals["Signals<br/>CVE feed, flaky detector"]
    approved -- "Work Order v0" --> api
    signals -- "Work Order v0" --> api
    subgraph factory["Factory control plane (this repo)"]
        api["Factory API v1"] --> wf["Playbook workflow<br/>(Temporal)"]
        wf --> ports["Ports: agent, CI, risk,<br/>lander, audit, store, kill switch"]
    end
    ports --> gh["GitHub<br/>branch, PR, checks, merge"]
    ports --> models["Models<br/>Anthropic API, Ollama, Bedrock"]
    ports --> evidence["Evidence<br/>audit events, traces, cost"]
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
    P --> Lander["Lander"]
    P --> Audit["AuditSink"]
    P --> Store["workorder.Store"]

    Kill -.- k1["flagd (all profiles)"]
    Agent -.- a1["fake | local: agenthttp → agent container | aws: AgentCore Runtime"]
    CI -.- c1["fake | local: cicontainer → ci-runner + GitHub checks | aws: Buildkite"]
    Risk -.- r1["fake | local: rules scorer (step 10) | aws: risk service"]
    Lander -.- l1["fake | factory serial queue (step 6) | native GitHub queue (GHEC)"]
    Audit -.- au1["fake (log) | local: hash-chained table (step 8) | aws: Firehose → S3 Object Lock"]
    Store -.- s1["memory | local: Postgres (step 7) | aws: DynamoDB"]
```

| Concern | `local` (Docker, no AWS) | `aws` (production) |
|---|---|---|
| Orchestration | Temporal dev server | Temporal on EKS + Aurora ([ADR-0007](docs/blueprint/decisions/ADR-0007-temporal-durable-orchestration.md)) |
| Agents | Strands in a plain Docker container | Strands on AgentCore Runtime microVMs ([ADR-0006](docs/blueprint/decisions/ADR-0006-hybrid-substrate-by-plane.md), [ADR-0010](docs/blueprint/decisions/ADR-0010-strands-agents-for-factory-mode.md)) |
| Models | `FACTORY_MODEL_PROVIDER=ollama` (default `qwen3.8:27b`) or `anthropic` (default `claude-sonnet-5-5`; also `claude-opus-5-5`, `claude-haiku-5-5`) | AgentCore Gateway + Bedrock, LiteLLM for others ([ADR-0009](docs/blueprint/decisions/ADR-0009-split-model-gateway.md)) |
| CI | `ci-runner` container + GitHub check runs | Buildkite on EKS ([ADR-0011](docs/blueprint/decisions/ADR-0011-buildkite-on-eks-with-bazel.md)) |
| Merge | Factory serial queue | Factory queue; native queue adapter on GHEC ([ADR-0008](docs/blueprint/decisions/ADR-0008-github-enterprise-and-merge-queue.md)) |
| Dashboard | Factory Console: standalone web app in Compose ([ADR-0015](docs/blueprint/decisions/ADR-0015-factory-console-and-run-read-model.md)) | Same Factory Console web app on EKS behind SSO, same read API |
| Infra | `docker compose` | CDK ([ADR-0013](docs/blueprint/decisions/ADR-0013-iac-tool.md)) |

Details: [`00-build-stack.md`](docs/blueprint/platform/00-build-stack.md) (`aws`) and
[`01-local-profile.md`](docs/blueprint/platform/01-local-profile.md) (`local`).

### 3. Local stack and trust boundaries

`make up-app` starts these containers. The volumes are the trust boundaries: the agent writes `workspace`, only
factoryd can see git metadata (`gitdata`), the GitHub token and Postgres (`store` network), and the CI runner has no
secrets and no network route out.

```mermaid
flowchart LR
    dev(["Engineer / curl"]) -- ":8080" --> factoryd
    subgraph host["Host"]
        ollama["Ollama :11434"]
        subgraph compose["docker compose (deploy/local)"]
            temporal["temporal :7233<br/>UI :8233"]
            flagd["flagd :8013<br/>deploy/flags"]
            factoryd["factoryd<br/>Factory API + worker<br/>holds GitHub App key / GITHUB_TOKEN"]
            agent["agent-upgrader :8090<br/>Strands, holds model key"]
            subgraph ci_net["network ci (internal: no egress)"]
                ci["ci-runner<br/>no secrets"]
            end
            subgraph store_net["network store (factoryd only)"]
                pg["postgres 127.0.0.1:5432<br/>Work Order store"]
            end
        end
        vws[("workspace")]
        vci[("citree")]
        vgit[("gitdata")]
        vpg[("pgdata")]
    end
    factoryd --> temporal
    factoryd --> flagd
    factoryd --> pg
    pg --- vpg
    factoryd -- "POST /invocations" --> agent
    factoryd -- "POST /invocations" --> ci
    agent -- "model calls" --> ollama
    agent --- vws
    factoryd --- vws
    factoryd --- vci
    ci --- vci
    factoryd --- vgit
    factoryd -- "fetch, push, PR, check runs" --> github["github.com"]
    agent -. "if provider=anthropic" .-> anthropic["api.anthropic.com"]
```

| Container | Image | Can see | Cannot see |
|---|---|---|---|
| `factoryd` | `deploy/docker/factoryd.Dockerfile` (Go, Alpine + git) | GitHub token, `workspace`, `citree`, `gitdata`, Postgres | Model keys |
| `agent-upgrader` | `deploy/docker/agent.Dockerfile` target `agent` | Model provider settings, `workspace` | GitHub token, git metadata, CI tree, Postgres |
| `ci-runner` | same Dockerfile, target `ci-runner` (no strands) | `citree` only | Any secret, the internet, the agent |
| `temporal`, `flagd` | upstream images | — | — |
| `postgres` | `postgres:17-alpine` (`pgdata` volume) | — | Reachable only from factoryd and host loopback |
| `egress-agent`, `egress-factoryd` | `deploy/docker/egress.Dockerfile` (Squid, deny by default) | The only exit of the agent (model endpoint) and of factoryd (`github.com`, `api.github.com`); `make egress-check` proves it ([ADR-0020](docs/blueprint/decisions/ADR-0020-egress-allow-list-proxy-local.md)) | Any other host |
| `host-edge` | same image, socat relay | Publishes `127.0.0.1:8080` and `:8090` for the containers on internal networks | — |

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
    participant LD as Lander

    Req->>API: POST /v1/workorders (validate schema + charter)
    API->>WF: start workflow (id = Work Order id)
    API-->>Req: 202 accepted
    WF->>KS: killed("agent")?
    WF->>AG: RunAgent(Work Order)
    AG->>GH: fresh tree → agent edits → commit → push factory/<id> → open PR
    AG-->>WF: branch, head SHA, PR, cost
    Note over WF: budget check (A0 stops here: shadow-completed)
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
    alt green lane: autonomy ≥ A3 and risk low within ceiling
        Note over WF: approver = policy
    else otherwise
        WF-->>Req: status awaiting-human
        Req->>API: POST /v1/workorders/{id}/decision
        API->>WF: signal human-decision
    end
    WF->>KS: killed("land")?
    WF->>LD: Land(PR, pinned SHA)
    WF-->>API: status landed (every step also emits an audit event)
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

### 7. Code map

```mermaid
flowchart LR
    main["cmd/factoryd"] --> api["internal/api"]
    main --> pb["internal/playbook"]
    main --> ks["internal/killswitch"]
    main --> ah["internal/agenthttp"]
    main --> cc["internal/cicontainer"]
    api --> pb
    api --> wo["internal/workorder"]
    pb --> wo
    pb --> fakes["internal/playbook/fakes"]
    ah --> forge["internal/forge"]
    cc --> forge
    wo -. "drift test" .- schema["contracts/workorder/v0"]
    ah -- "HTTP /invocations" --> agents["agents/ (Python)<br/>dependency_upgrader, ci, kit"]
    cc -- "HTTP /invocations" --> agents
```

| Path | What |
|---|---|
| `contracts/workorder/v0/` | Work Order JSON Schema; `TestSchemaMatchesGoTypes` fails on drift |
| `internal/workorder/` | Go types, charter ceilings, validation, store |
| `internal/playbook/` | Temporal workflow, activities and the `Ports` interfaces; `fakes/` for every port |
| `internal/api/` | Factory API v1 and the Temporal runner |
| `internal/killswitch/` | OpenFeature/flagd kill switch, fail-closed |
| `internal/agenthttp/` | Real agent runner: clone, call agent, commit/push, find-or-open PR |
| `internal/cicontainer/` | Container CI: exact-SHA checkout, `ci-runner`, GitHub check runs |
| `internal/forge/` | The one git safety wrapper, GitHub client and heartbeat |
| `agents/src/factory_agents/` | `dependency_upgrader` (Strands agent), `ci` (stdlib CI runner), `kit` (workspace sandbox, budget, models, HTTP runtime) |
| `deploy/` | `local/` Compose stack, `docker/` images, `flags/` flagd definitions |
| `test/e2e/` | Separate Go module: real in-process Temporal server |
| `docs/blueprint/` | Pillars, ADRs, platform docs, roadmap |

## Where to start reading

1. This README, then [`AGENTS.md`](AGENTS.md): the invariants tests guard (contract first, kill switch fails closed,
   budget after every step, workflow determinism, agents never weaken tests, AWS optional).
2. [`docs/blueprint/00-foundations/`](docs/blueprint/00-foundations/) for the *why*, then
   [ADR-0001](docs/blueprint/decisions/ADR-0001-aidlc-as-plan-contract.md) (the Work Order) and
   [ADR-0014](docs/blueprint/decisions/ADR-0014-local-first-aws-optional.md) (profiles).
3. Code, in this order: [`workorder.go`](internal/workorder/workorder.go) →
   [`charter.go`](internal/workorder/charter.go) → [`activities.go`](internal/playbook/activities.go) (the ports) →
   [`workflow.go`](internal/playbook/workflow.go) → [`api.go`](internal/api/api.go) →
   [`cmd/factoryd/main.go`](cmd/factoryd/main.go) (wiring and flags).
4. Run it: `make doctor setup test test-e2e`, then `FACTORY_AGENT=fake make up-app demo-create demo-get`, and open the Temporal UI at
   http://localhost:8233 to watch the workflow.
5. Pick up the next step in [`01-local-profile.md`](docs/blueprint/platform/01-local-profile.md).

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

Local profile first ([ADR-0014](docs/blueprint/decisions/ADR-0014-local-first-aws-optional.md),
[`01-local-profile.md`](docs/blueprint/platform/01-local-profile.md)); AWS follows. Steps 1–3, 5, 7, 8 and 14 are done.
1. Step 6: factory serial merge queue `Lander` (lands the sandbox PR for real).
2. Step 4: GitHub App for the factory instead of a personal token.
3. Steps 7–11: Postgres store and hash-chained audit (done), in-process Cedar gate (built, ADR-0018), rules-only risk scorer, OTel Collector + Jaeger.
4. Steps 12–13: egress allow-list and container hardening; the no-AWS CI job.
5. `aws` profile: [ADR-0013](docs/blueprint/decisions/ADR-0013-iac-tool.md) IaC → `factory-control`, EKS, Aurora,
   Temporal; AgentCore Runtime adapter; Firehose audit; gateway spike ([ADR-0009](docs/blueprint/decisions/ADR-0009-split-model-gateway.md)).
