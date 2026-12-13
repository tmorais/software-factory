# Spec 49: Self-hosting, the factory builds its own features

| Field | Value |
|---|---|
| Issue | #49 |
| Pillar / ADR | P13 (also P15, P02, P09) / ADR-0001, ADR-0003, ADR-0014, ADR-0021, ADR-0022 (ADR-0024 pending, #48) |
| Status | Draft |

## Problem
The owner decided on 2026-12-13 (#49) that, once the foundation is finished, new features of this repo are built by
the factory itself (Work Order, agent, CI, risk, policy gate, Lander) and no longer by Claude Code subagents. The
control plane has every real local adapter (local-profile steps 1-13) but has only landed trivial changes on
`tmorais/factory-sandbox`. Nothing yet says when the foundation counts as done, how an issue plus a spec becomes a
Work Order for this repo, how a feature (charter ceiling A2, so a human gate) meets the `pr-reviewer` agent
(ADR-0022), or what the kill switch and budget look like for runs that change the factory's own code. This spec
proposes those rules so the owner can decide them before cutover. P13 asks that the factory improve itself; it also
requires that no self-modification reaches production without a human-merged PR (P13 section 3). This spec reads
"human-merged" together with ADR-0022 (see Autonomy).

## Scope
- **In:** exit criteria for "foundation done"; the spec-and-issue to Work Order flow; the autonomy level per work
  class for self-changes; where the reviewer and the proof of work sit in the loop; kill switch, budget and model
  rules for self-hosted runs; scenarios `S49-<n>` for all of it; the open questions the owner must answer.
- **Out:** any code, test, schema, policy or workflow change. Each implementation slice gets its own issue and, where
  it adds technology or reverses a decision, its own ADR. A Council decision on the charter. Self-hosting of other
  repos. Anything from ADR-0024 itself (spec template, proof format); this spec only depends on it.
- **Out of the first cutover:** self-changes to the guardrail set (see forbidden paths). Those stay with the
  coordinating session and the owner until a later owner decision lifts them.

## Contract
Nothing in this section changes today's contracts. Everything marked *proposed* is built by later slices; a Work
Order field change follows invariant 1.

### 1. Exit criteria for "foundation done" (proposed)
Cutover happens when every row below is checkable and true on `main`, and the owner records
`Owner decision (<date>): cutover` on #49. Rows 1-6 are factory capability; rows 7-9 are evidence; row 10 is the
gate on the method.

| # | Criterion | How it is checked |
|---|---|---|
| 1 | Local-profile steps 1-14 are done. Today 1-13 are done and step 14 (Console) is half done: v0 is built, v1 remains | `platform/01-local-profile.md` shows every step as done, Console v1 included (timeline from audit, agent runs, queue, stats; ADR-0015, ADR-0023 once written) |
| 2 | All real adapters are the self-hosting configuration: `-agent=http -ci=container -risk=rules -lander=github -policy=cedar -store=postgres -audit=postgres`, OTel on (`make up-otel`), GitHub App identity | A documented config (`deploy/local/self-hosting.env.example`, proposed). factoryd refuses a Work Order whose `target.repo` is this repo when any adapter is a fake (S49-12) |
| 3 | This repo has a verification command the `ci-runner` can run with no network and no `.git`: `make verify` (lint, Go unit, Python unit), and the `ci-runner` image holds the toolchain | `make verify` passes on `main` inside `ci-runner`. Today there is no `verify` target and the image has no Go toolchain, so this is new work |
| 4 | Run state survives a restart: Temporal persists to Postgres (local-profile step 7 gap) | Restart Temporal during an `awaiting-human` run; the run resumes and still lands. A self-hosted run waits on a human gate for up to 72 h, which the in-memory dev server cannot hold |
| 5 | The known adapter gaps that matter more when the target is this repo are closed: (a) a pre-push check of forbidden paths and secrets (a denied change today still reaches a pushed branch; step 3 and step 9 gaps), (b) tokens of a failed attempt count toward the budget, (c) a failed Work Order comments why on its PR, (d) red checks after `update-branch` loop back to Auto-Fix instead of failing | One scenario each: S49-3, S49-6, S49-15 and the existing Lander tests |
| 6 | The reviewer can act as the A2 approver: the decision endpoint records a principal, accepts only listed principals for self-hosted Work Orders, and the Console shows who decided | S49-9, S49-14. Gated by the owner's answer to open question 1 |
| 7 | A Work Order compiler turns an approved spec plus its issue into a valid Work Order (proposed: `make wo-from-spec SPEC=docs/specs/<n>-<slug>.md`, built on `workorder.Validate`) | S49-2 |
| 8 | Live evidence on `factory-sandbox` with the exact self-hosting configuration: at least 5 Work Orders, at least 4 landed, and each of these seen once: Auto-Fix recovers red CI; a forbidden-path change is denied; a kill-switch halt; a budget halt; a human-gate approval and a human-gate rejection | The run list and audit chains; `make audit-verify` is OK; the owner reads the Console |
| 9 | Baseline of the subagent flow, measured before cutover on the PRs delivered so far: cost per merged PR, wall-clock per PR, review rounds per PR, share of PRs the reviewer sent back. Cutover is not judged "better" without it | A short table in the cutover decision comment on #49 (P11, tenet 5) |
| 10 | Spec-driven development is in place: ADR-0024 is merged (spec template, scenario IDs, proof of work, reviewer gates 6 and 7), and an ADR for this decision is Accepted | The files exist on `main`; ADR numbering is ADR-0025 or later (ADR-0023 is reserved for Console v1) |

Blueprint items that gate cutover, and the ones that do not:

| Item | Gates cutover? | Why |
|---|---|---|
| ADR-0003 policy gate, ADR-0018 Cedar | Yes, done | The gate and its forbid rules are the denial path in S49-3 |
| ADR-0004 capacity (queue wait and land time metrics) | Yes, done (step 6, step 11) | Serial queue and its metrics exist; self-hosted runs add load of one PR at a time |
| ADR-0014, invariant 9 (AWS optional) | Yes, done (step 13) | Self-hosting runs on the `local` profile |
| ADR-0015 Console v1 | Yes (row 1) | Step 14 is in the owner's definition; it is also how the owner audits a run |
| ADR-0021, ADR-0022, ADR-0024 | Yes (rows 6, 10) | The merge path, work tracking and proof of work are the same for factory PRs |
| P08 per-agent identity | No | One GitHub App in `local` (step 4). Needed before A3 self-changes |
| P09-D02 audit fields (`evidence_hashes`, `decision`, `trace_id`) | No for A2, yes before any A3 self-change class | A2 has a recorded human decision; A3 relies on policy evidence alone |
| P07 blast radius and mutation score in the risk score | No for A2, yes before A3 | The A2 gate is a decision by a reviewer, not by the score |
| P13 loops (paper cuts, rule learning, FactoryBench) | No | Self-hosting is the first use of P13; those loops come later |
| P15 promotion evidence (50 shadow runs, dwell time) | No for A2 under a waiver (open question 4) | Needs the pillar lead's waiver for one repo |

### 2. Flow: issue and spec to Work Order (proposed)
```
issue (on the project, Pillar/ADR/Step set) + spec (Status Approved, no open questions)
        |  wo-from-spec (human-run, no model call)
        v
Work Order (v0)  --API-->  playbook: agent -> PR -> checks/Auto-Fix -> risk -> gate -> human gate -> Lander
        ^                                                                         |
        '------- reviewer agent (ADR-0022) posts the decision for the A2 gate ----'
```

The compiler is deterministic and does not call a model. It refuses (non-zero exit, nothing sent) when the spec is not
`Approved`, still lists open questions, has no scenarios, names an issue that is not on the Software Factory project
with Pillar, ADR and Step set, or when `main` has a red required check (S49-17).

| Work Order field | Source |
|---|---|
| `id` | next free `wo-<year>-<seq>` from the store |
| `tenant` | `{org: tmorais, team: factory, project: software-factory}` (config) |
| `target` | `{repo: "tmorais/software-factory", base_branch: "main"}` |
| `work_class` | the issue's class label (`feature`, `bugfix`, `refactor`, `dependency-upgrade`, `cve-patch`, `flaky-test`, `migration`); a missing label stops the compiler |
| `autonomy_level` | the table in Autonomy below, never above `workorder.MaxAutonomy` |
| `intent_ref` | required for `feature` and `refactor` (`aidlc/spaces/` prefix, validated). Proposed: a pointer record `aidlc/spaces/factory/intents/<issue>-<slug>/` that links the approved spec, added in the same PR as the spec (open question 6) |
| `plan.units` | one unit per scenario, in ID order: `S<issue>-<n>: <title>. Given <...>. When <...>. Then <...>. Add a test tagged "spec: S<issue>-<n>" at level <level>.` The agent's task is built from the units (local-profile step 3), so units are its whole instruction; the spec path is added as the last unit |
| `plan.contracts` | `spec:docs/specs/<n>-<slug>.md`, `issue:tmorais/software-factory#<n>`, plus the Contract section's interface names. These are free-form strings in v0; a typed `source` field is a later, additive contract change (invariant 1) |
| `plan.verification_command` | `make verify` (criterion 3). The agent cannot change it (invariant 7) |
| `policy.risk_ceiling` | `medium` (`low` for dependency, CVE and flaky classes) |
| `policy.forbidden_paths` | see below |
| `policy.budget` | `{tier: "self", max_usd: <by class>}`; see Budget |
| `provenance` | `{requested_by: "human", principal: "agent://factory/self-hosting@software-factory"}` |

**Forbidden paths.** Always, for self-hosted runs (the guardrail set; each entry has a reason in AGENTS.md or an ADR):

| Path | Why |
|---|---|
| `.claude/**` | reviewer and agent definitions, settings (ADR-0022 escalation list) |
| `.github/**` | workflows, PR template, rulesets' companions (ADR-0021, ADR-0022) |
| `docs/proofs/**` | implementers never edit proofs (#48) |
| `internal/workorder/charter.go` | charter ceilings, a one-way door (invariant 2) |
| `policies/**` | the Cedar policy gate (ADR-0018) |
| `docs/blueprint/decisions/**` | ADRs and the generated decision log; decisions are human or coordinator work (CLAUDE.md) |
| `AGENTS.md`, `CLAUDE.md` | the review and work-tracking rules |
| `deploy/flags/**` | kill-switch definitions (invariant 3) |

For the first cutover, also forbidden, and lifted one by one by owner decision (open question 3):
`internal/playbook/workflow.go` (determinism and `GetVersion`, invariant 6), `internal/killswitch/**`,
`internal/lander/**`, `internal/policy/**`, `internal/risk/**`, `internal/audit/**`, `internal/forge/**`,
`contracts/workorder/**`, `Makefile`, `deploy/**`, `scripts/**`, `.gitignore`. The rule behind the list: in the first
phase the factory may not change the code that judges, merges, records or kills it.

Since `forbidden_paths` matching in the scorer is as lax as the agent's `fnmatch`, never stricter, the list uses `dir/**`
and exact file names only.

### 3. Autonomy for self-changes
Ceilings are in `charter.go` and are not changed by this spec (invariant 2).

| Work class (self-change) | Ceiling | Start at | Gate at the end |
|---|---|---|---|
| `feature`, `refactor` | A2 | A2 | Human gate (ADR-0003, AI-DLC). Always waits: a feature never reaches the green lane |
| `bugfix` (with a failing repro test first) | A3 | A2 | Human gate. A3 needs Council (P15-D05) and the A3 prerequisites in the table above |
| `dependency-upgrade`, `cve-patch`, `flaky-test` | A4 | A2 | Human gate. These need a feed that does not exist for this repo yet, so they are not in the first cutover |
| `migration` | A4 | not used | Out of scope |

Why start every class at A2, not A0 or A1: A2 adds Auto-Fix (workflow: Auto-Fix needs rank >= A2) and keeps a human
gate. P15 asks for dwell time and shadow evidence per level (P15-D03); this spec asks for a waiver for one repo
(open question 4) because 50 shadow runs and 8 weeks per level cannot be collected on one repo at the pace of one
feature at a time.

**How the A2 human gate maps to the `pr-reviewer` agent.**
- The workflow's human gate is a signal (`POST /v1/workorders/{id}/decision`, `{by, approve, reason}`). It waits up to
  72 h (`HumanGateTimeout`) and records `gate.human-requested` and `gate.human-decided` with `by`.
- ADR-0022 says every PR to `main` is reviewed and merged by the reviewer, and that `charter.go` does not govern this
  repo's own PRs. A factory PR is also a PR to `main`, so both rules apply and must not fight each other.
- **Proposed mapping: the reviewer decides; the Lander merges.** The factory's Lander is the only thing that merges
  a factory PR (squash, pinned to the verified SHA, after update-branch and re-verification; local-profile step 6). The
  reviewer does not run `gh pr merge` on a factory PR. It reviews the PR under the ADR-0022 gates, then posts the
  decision with `by = agent://reviewer/pr-reviewer@software-factory`. `approve=true` lets the Lander proceed;
  `approve=false` ends the Work Order `rejected`. Merging twice, or merging around the Lander, would skip the Lander's
  re-verification and its kill-switch check, so the reviewer never merges a factory PR itself.
- **The GitHub ruleset still applies.** `protect-main` requires a PR, squash only, and the checks `work-item`, `go`,
  `agents`, `compose-demo`, `egress` and `images`. The factory's GitHub App is not a bypass actor, so a 405 from the merge
  API stays a `BaseProtection` failure. The factory PR must close exactly one issue (`Closes #N`; the `work-item` check
  fails otherwise), so a Work Order for this repo must carry its issue (`issue:` in `plan.contracts`).
- **Decision binding.** The reviewer records the head SHA it reviewed. The Lander only merges that SHA; if the head
  moves (update-branch, a new push), the earlier decision does not cover it and the reviewer must review again
  (S49-13). This needs the decision payload to carry `head_sha` (proposed contract change to `HumanDecision`).
- **Who may decide.** Today the decision endpoint is unauthenticated and bound to loopback. For Work Orders on this repo
  the API accepts a decision only from a configured allow-list (`owner`, `agent://reviewer/pr-reviewer@software-factory`);
  anything else is a 403 and is audited (S49-14).
- **Is that a charter change?** Probably not, if the delegation is scoped to this one repo and made by the owner:
  ADR-0022 already lets the reviewer stand in for the owner as merger for this repo's PRs, and the charter's
  ceilings, classes and the Cedar green-lane rule stay as they are. It would be a charter change, and a one-way door
  (ADR-0003, P15-D05: Council), the moment an agent satisfies a human gate for any other repo, for a class at A3 or
  above, or in `aws`. The first case is for the owner to decide (open question 1); the other three are out of scope
  and need Council. P13 section 3 ("no self-modification reaches production without a human-merged PR") is read as
  "merged under the ADR-0022 rule". If the owner disagrees, the fallback is that the owner posts the decision and the
  reviewer only advises.
- **Not delegated.** When a factory PR would hit an ADR-0022 escalation (new technology, one-way door, loosened policy,
  credentials, data deletion, guardrail change, third review round), the reviewer sends no decision, adds
  `needs-human` and leaves the Work Order to wait for the owner. The forbidden-paths list is built so the first-cutover
  agent cannot produce most of these, but the reviewer still checks.

### 4. Where the reviewer and the proof of work sit in the loop
```
agent -> PR -> checks (auto-fix) -> risk -> policy gate --deny--> rejected
                                                 |
                                          require-human
                                                 |
                  awaiting-human: reviewer runs lint, unit, e2e, Postgres, spec trace (ADR-0024 gates 6, 7)
                                                 |
                       decision {by=reviewer, head_sha, proof_ref, approve}
                                                 |
                              kill check -> Lander (update-branch, re-verify, squash) -> landed
```
- The reviewer sits at the human gate, after the policy gate and the risk score, before the Lander. Its inputs are the
  PR, the audit trail and CI evidence; it re-derives facts and does not trust the factory's own report (ADR-0022
  independence). The reviewer is a different principal and a fresh run from the agent that wrote the change.
- Trigger. In the first cutover the coordinating session starts a fresh reviewer run when the Console or
  `GET /v1/workorders/{id}` shows `awaiting-human`. Running the reviewer as a service inside the factory is a later slice.
- **Proof of work** (ADR-0024 / #48): the reviewer produces a sanitized `PROOF.md` with logs, a spec trace table
  (scenario, test, result), CI links and the gate checklist. The proof reference goes into the decision (`proof_ref`) and
  so into `gate.human-decided`, and into the project's Proof field.
- **Conflict to resolve.** #48 has the reviewer commit `docs/proofs/pr-<N>/` to the PR branch. For a factory PR that
  commit moves the head, which the Lander treats as `HeadMoved`, and the path is on `forbidden_paths`, which the scorer and
  the `forbidden-paths` policy would deny. See open question 5 for the options and the recommendation.

### 5. Kill switch
- Invariant 3 holds unchanged: the global flag `factory-kill-global` and the per-class flags
  `factory-kill-<class>` (`deploy/flags/`) are checked before the agent, before Auto-Fix and before land, and the Lander
  checks again right before the merge. An unreadable flag counts as killed (fail closed).
- **Proposed:** one more flag, `factory-kill-self-hosting`, checked for Work Orders whose `target.repo` is this repo, so
  the owner can stop self-changes and keep the factory running on other repos. It is a flag definition under
  `deploy/flags/` (guardrail set, a human change) plus a check in the activity that already reads the other flags.
- The reviewer reads kill state (`GET /v1/system`) before it posts an approval and posts none while any applicable flag is
  on. This is a courtesy; the Lander's check is what enforces it.
- **Stop the line:** if `main` goes red after a factory PR lands (any required check red on the merge SHA), the owner or
  the coordinating session flips the global flag and the compiler refuses new self-hosted Work Orders until `main` is
  green (S49-17). Automating that flip is a later slice (P13 self-repairing main).
- Drill (P15 fitness function, under 2 minutes to effect): part of exit row 8.

### 6. Budget
- Invariant 4 holds: the budget is enforced after every token-spending step, and a breach ends the Work Order
  `halted` before land. Exit row 5(b) makes failed attempts count too.
- **Proposed per-Work-Order caps** (`policy.budget.max_usd`, tier `self`), to be recalibrated after the first 5 runs:

  | Class | `max_usd` |
  |---|---|
  | `feature` | 15 |
  | `refactor` | 15 |
  | `bugfix` | 8 |
  | `dependency-upgrade`, `cve-patch`, `flaky-test` | 5 |

  The numbers are a first guess to be replaced with measured cost per landed change (P12); the baseline in exit row 9
  gives the subagent-flow comparison. Uber's rule-learning loops use a $5 cap per run (P13), which is the reference for the
  small classes.
- **Not in v0, proposed as a follow-up:** a monthly cap across all self-hosted Work Orders. Nothing enforces one today.
  The mitigation until then is one active self-hosted Work Order at a time and the owner reading `/v1/stats` spend.

### 7. Model and provider
- Local profile, per ADR-0014: `FACTORY_MODEL_PROVIDER` is explicit and fails closed; never `model=None`.
- **Proposed:** self-hosted runs use `anthropic` with `claude-sonnet-5-5` for the implementing agent. The one live
  `ollama` run (`qwen3.8:27b`) landed a one-file change, while the earlier default (`gemma4`) failed closed on a trailing
  newline; neither shows that a local model can change this repo's Go and Temporal code. `ollama` is allowed for
  shadow (`A0`) comparison runs and cheap classes only after FactoryBench-style results exist (ADR-0005), reported per
  provider and never mixed (ADR-0014).
- The API key lives in the agent's environment only (ADR-0014 rule 3); factoryd holds none. The egress allow-list for the
  agent is `api.anthropic.com:443` (ADR-0020).
- The reviewer is a Claude Code subagent on Sonnet (`.claude/agents/pr-reviewer.md`), so it shares a model family with the
  implementing agent, the risk ADR-0022 names. The mitigation stays: fresh context, re-derived facts, written gates, and
  the forbidden-paths list. If a defect escapes, ADR-0022's trigger applies and the reviewer moves to a different model.

### 8. Self-protection rules
- The factory does not deploy or restart itself. A landed change reaches the running factoryd only when the owner rebuilds
  (`make up-app`); deploy stays pull-based (ADR-0012, invariant 8).
- One active self-hosted Work Order at a time (proposed config). The Lander's per-repo slot already serializes landing.
- No credentials appear in the repo, in a Work Order or in an agent's environment other than the model key; the GitHub App
  key stays with factoryd only (local-profile step 4).

## Scenarios
Each scenario needs at least one test tagged `// spec: S49-<n>` before this spec is Implemented. This PR ships none; a
Draft spec is expected to have none. "e2e (future)" is the in-process Temporal suite in `test/e2e`; "live (future)" is a
run on the real local stack against `tmorais/factory-sandbox` (exit row 8).

### S49-1: A feature is built end to end by the factory
- **Given** an Approved spec with scenarios, its issue on the project, the self-hosting configuration up and no kill flag
  on, and `main` green
- **When** the compiler turns them into a Work Order (`feature`, A2) and the owner submits it
- **Then** the agent opens a PR that closes the issue; checks pass (via Auto-Fix if needed); the risk scorer and the gate
  yield `require-human`; the reviewer approves with `by=agent://reviewer/pr-reviewer@software-factory`; the Lander
  squash-merges the verified SHA; the Work Order is `landed` with `approved by agent://reviewer/...`; `make audit-verify`
  is OK; the issue is Done
- **Test level:** e2e (future); live (future)

### S49-2: The compiler maps an approved spec to a valid Work Order
- **Given** an Approved spec with scenarios `S<n>-1..k` and its issue
- **When** `wo-from-spec` runs
- **Then** the Work Order passes `workorder.Validate`; `plan.units` has one unit per scenario in ID order, each naming its
  ID, level and Given/When/Then; `plan.verification_command` is `make verify`; `forbidden_paths` contains the whole
  guardrail set; `target.repo` is this repo; `autonomy_level` is not above the class ceiling; `budget.max_usd` is the class
  cap
- **Test level:** unit (future)

### S49-3: A forbidden path blocks the change
- **Given** a self-hosted Work Order whose agent edits a file under `.github/**` (or any forbidden path)
- **When** the pre-push check or, failing that, the risk scorer and the policy gate see the diff
- **Then** the change is never pushed, or, if pushed, the gate emits `outcome=deny` with the `forbidden-paths` policy ID;
  the Work Order is `rejected`; no human signal can override it; nothing lands
- **Test level:** e2e (future); the Cedar and rules parts exist as unit tests for the scorer and policies

### S49-4: A charter ceiling blocks a feature above A2
- **Given** a feature Work Order for this repo with `autonomy_level` A3
- **When** the compiler builds it, or it is posted to the API
- **Then** the compiler refuses to emit it; the API returns 400 naming the ceiling A2; `charter.go` is unchanged; if it
  somehow reached the gate, Cedar requires a human
- **Test level:** unit (future) for the compiler; API validation covered by existing `workorder.Validate` tests

### S49-5: The kill switch halts a self-hosted run
- **Given** a self-hosted Work Order is running
- **When** `factory-kill-global`, `factory-kill-feature` or `factory-kill-self-hosting` is turned on, or flagd is unreadable
- **Then** the Work Order ends `halted` before the next agent, Auto-Fix or land step, the Lander fails its own pre-merge
  check if it is already queued, nothing merges, and the audit trail names the step and the flag
- **Test level:** e2e (future)

### S49-6: A budget breach halts the run
- **Given** a self-hosted Work Order with `max_usd` below the cost of its agent and Auto-Fix attempts, including a failed
  attempt
- **When** spend after any step exceeds the cap
- **Then** the Work Order is `halted` with the over-budget reason before land; the failed attempt's tokens were counted
- **Test level:** e2e (future)

### S49-7: The reviewer rejects the change
- **Given** a factory PR waiting at the human gate that violates a gate (for example, a scenario has no tagged test)
- **When** the reviewer posts `approve=false` with a reason
- **Then** the Work Order is `rejected` with `rejected by agent://reviewer/...: <reason>`; the PR stays open with the review
  comment; nothing lands; a follow-up is a new Work Order (open question 7)
- **Test level:** e2e (future)

### S49-8: A scenario without a passing test cannot be approved
- **Given** a spec with scenarios and a factory PR whose tests do not cover one of them
- **When** the reviewer builds the spec trace table (ADR-0024 gate 7)
- **Then** the reviewer posts `approve=false` naming the scenario; the proof shows the missing row
- **Test level:** e2e (future)

### S49-9: The reviewer approval is recorded and bound to a SHA
- **Given** a factory PR at the human gate with head SHA `X`
- **When** the reviewer approves with `head_sha=X` and a `proof_ref`
- **Then** `gate.human-decided` records `by`, `approve`, `head_sha` and `proof_ref`; the Lander merges only `X`; the Console
  timeline shows the decider
- **Test level:** e2e (future)

### S49-10: Auto-Fix recovers red CI
- **Given** a self-hosted Work Order whose first commit fails `make verify`
- **When** Auto-Fix runs with the output tail
- **Then** the second commit passes, the audit trail shows `checks.failed`, `autofix`, `checks.passed`, and the run continues
  to the gate; a third failure ends the Work Order `failed` and the PR carries the reason (S49-15)
- **Test level:** e2e (future); live (future)

### S49-11: The verification command and the tests cannot be weakened
- **Given** an agent edits `Makefile`'s `verify` target, deletes or skips a test, or loosens an assertion
- **When** the scorer and gate evaluate the diff
- **Then** `Makefile` is a forbidden path in the first cutover, the `tests-weakened` and `verification-changed` policies
  deny, the Work Order is `rejected`
- **Test level:** e2e (future); unit tests for the scorer and policies exist

### S49-12: A fake adapter is refused for a self-hosted Work Order
- **Given** factoryd is started with any fake adapter (agent, CI, risk, Lander, policy, store or audit)
- **When** a Work Order targeting this repo is created
- **Then** the API returns 409 naming the fake adapter; no workflow starts
- **Test level:** unit (future); integration (future)

### S49-13: The base or the head moves after review
- **Given** a reviewed factory PR and another PR lands first, or someone pushes to the branch
- **When** the Lander updates the branch and re-verifies, or finds a new head
- **Then** the Lander merges only a verified head; an approval for an older SHA is not enough and the Work Order fails
  `HeadMoved` or waits for a new decision; a moved head needs a new review
- **Test level:** e2e (future); Lander behaviour exists as unit tests

### S49-14: A decision from an unlisted principal is refused
- **Given** a self-hosted Work Order at the human gate
- **When** `POST /v1/workorders/{id}/decision` arrives with `by` not on the allow-list
- **Then** the API returns 403, the signal is not delivered, an audit event records the attempt, and the gate keeps waiting
- **Test level:** integration (future)

### S49-15: A failed Work Order explains itself
- **Given** a self-hosted Work Order ends `failed`, `rejected` or `halted` with an open PR
- **When** the workflow finishes
- **Then** the PR gets a comment with the status and reason, and the Console shows the same reason
- **Test level:** e2e (future)

### S49-16: Nobody answers the human gate
- **Given** a Work Order at the human gate and no decision (or the reviewer escalated with `needs-human`)
- **When** `HumanGateTimeout` (72 h) passes
- **Then** the Work Order ends `rejected` with `no human decision within 72h0m0s`; nothing lands; the PR stays open
- **Test level:** e2e (exists as a playbook test for the timeout; self-hosting variant future)

### S49-17: The compiler refuses to start work when `main` is red
- **Given** a required check on `main`'s head is red, or the global kill flag is on
- **When** `wo-from-spec` runs
- **Then** it exits non-zero with the red check or flag named and sends nothing
- **Test level:** unit (future)

### S49-18: The proof of work is attached
- **Given** a reviewer approval for a factory PR
- **When** the proof is sanitized (ADR-0024)
- **Then** the decision carries a `proof_ref` that resolves to a sanitized `PROOF.md`; an unsanitizable proof blocks the
  approval; the project's Proof field is set after the merge
- **Test level:** e2e (future)

## Non-functional
- **Cost.** One self-hosted Work Order is bounded by `max_usd`; one reviewer run is not charged to a Work Order and is not
  capped here (ADR-0022 notes about 20 minutes of CI wait per run).
- **Concurrency.** One active self-hosted Work Order. The Lander's per-repo slot serializes landing and caps the wait at
  30 minutes (local-profile step 6).
- **Security and redaction.** No prompts or file contents in telemetry (step 11); no credentials in proofs; the
  agent's environment holds the model key only; the GitHub App key stays with factoryd (ADR-0014 rule 3). Plain Docker
  with trusted repos only: self-hosting is a trusted repo by definition, and the first untrusted repo triggers the
  ADR-0014 isolation revisit.
- **Telemetry.** Self-hosted runs appear in the Console with the same fields as any run; `factory.workorders` and the Lander
  histograms need no change. Adding a `self_hosted` attribute is allowed.
- **Dependency unavailable.** GitHub or the model API down: the activity retries and the Work Order stays running; Temporal or
  Postgres down: factoryd exits at startup, never falls back to fakes (existing rule); flagd unreadable: killed.
- **Recovery.** If the factory breaks itself (a landed change breaks `make up-app` or the e2e suite), the global kill
  flag stops new runs, and recovery is a human or coordinating-session PR through the existing ADR-0022 path.
- **Decision hygiene.** This spec states a policy for self-changes and proposes allow-listed decision principals and a
  kill flag. When the owner approves it, an ADR (ADR-0025 or later, door type recorded, fitness function below) captures it.

## Fitness function (proposed, for the ADR)
- 100% of factory-landed PRs to this repo have a `gate.human-decided` audit event by an allow-listed principal, a
  `proof_ref`, and a squash commit whose SHA equals the decided `head_sha`.
- Zero factory-landed PRs touch the guardrail set.
- Change failure rate of factory-landed changes is at or below the subagent-flow baseline (exit row 9), measured as
  reverts and red-`main` events per 30 days. Demote to the subagent flow on any breach.

## Open questions
Cutover does not start until the owner answers 1 to 4. Each has a recommendation.

1. **May the reviewer agent stand in for the A2 human gate on self-changes?**
   *Recommendation: yes, for `tmorais/software-factory` only, for `feature`, `refactor` and `bugfix` at A2.* The owner records
   `Owner decision (<date>)` on #49. The reviewer decides and the Lander merges (never both). The delegation is not a
   charter change as long as it stays scoped to this repo and below A3; widening it is a Council one-way door.
   If the owner says no, the reviewer only advises and the owner posts the decision.
2. **Which model or provider runs self-hosted?**
   *Recommendation: `anthropic` with `claude-sonnet-5-5` for the implementing agent; no Ollama in the first cutover.* Revisit
   `claude-opus-5-5` for a feature that fails twice on Sonnet. Keep the reviewer on Sonnet, and move it to a different model
   if a defect escapes (ADR-0022 trigger). Ollama comes back for A0 comparison runs after a FactoryBench-style result
   exists.
3. **Which paths are forbidden, and which are lifted first?**
   *Recommendation: the "always" set plus the "first cutover" set in Contract section 2.* Lift, in this order and one owner
   decision each, once five features have landed cleanly: `deploy/**` and `scripts/**` first, `internal/risk/**` and
   `internal/audit/**` second; keep `workflow.go`, `lander`, `policy`, `killswitch`, `charter.go`, `policies/**`
   and `.claude/**` and `.github/**` forbidden for good until a human-led review of each.
4. **What is the budget per Work Order, and may P15's promotion evidence be waived for this repo?**
   *Recommendation:* caps of 15 USD (feature, refactor), 8 USD (bugfix), 5 USD (dependency, CVE, flaky), recalibrated after
   5 runs, no monthly cap yet but one active Work Order at a time. For P15-D03: the pillar lead (owner) waives the shadow
   and dwell evidence for A0 to A2 on this repo only, on the condition that cutover rows 8 and 9 pass; A3 for any self-change
   class keeps the full evidence and Council approval.
5. **How does the proof of work get committed for a factory PR?** The #48 flow (reviewer commits `docs/proofs/pr-<N>/`
   to the PR branch) moves the head and touches a forbidden path.
   *Recommendation:* for the first cutover the reviewer does not commit to factory branches. It publishes the sanitized proof
   as a separate docs-only PR after the merge (merged by a second, fresh reviewer run under the docs-only exemption), and
   the decision's `proof_ref` is the sha256 of the sanitized `PROOF.md`, which the follow-up PR commits unchanged. Moving to the
   branch commit later needs a workflow change behind `workflow.GetVersion` and a narrow, owner-approved exemption
   for `docs/proofs/pr-<N>/**`, so it is a separate spec. This deviates from #48's "goes in with the squash merge", and
   the owner should confirm it.
6. **How does a feature meet the `intent_ref` rule (`aidlc/spaces/` prefix, required for feature and refactor)?**
   There is no `aidlc/` directory in this repo.
   *Recommendation:* a pointer record `aidlc/spaces/factory/intents/<issue>-<slug>/README.md` added in the same PR as the
   spec, linking the Approved spec and the issue. No contract change. Do not loosen the schema pattern; that is a contract
   change (invariant 1) and ADR-0001 territory.
7. **What happens after a rejection?**
   *Recommendation:* `rejected` stays terminal. The reviewer's comment is the change request; the owner or coordinator
   edits the spec or units and compiles a new Work Order that references the old one in `plan.contracts`
   (`supersedes:wo-...`). A loop-back to the agent inside the same Work Order is a later workflow change.
8. **Which work classes go first?**
   *Recommendation:* (1) small `feature` Work Orders of size S with 1-3 scenarios, because that is the owner's decision and
   A2 is where a feature always stays; (2) `bugfix` with a failing repro test; (3) `refactor`; defer `dependency-upgrade`,
   `cve-patch` and `flaky-test` until a signal feed exists for this repo (they are the classes that can reach A4 later).
   Run the first feature on `factory-sandbox` with the exact configuration (exit row 8) before pointing at this repo.
9. **Who triggers the reviewer?**
   *Recommendation:* the coordinating session, on `awaiting-human`, for the first cutover; a Compose-hosted reviewer service
   is a follow-up spec. The coordinating session never decides and never merges (ADR-0021, ADR-0022).
