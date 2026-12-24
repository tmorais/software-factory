# AGENTS.md — software-factory

Canonical instructions for any coding agent in this repo (Claude Code, Kiro, Codex, Cursor).
`CLAUDE.md` imports this file. Keep rules here, not in harness-specific files (ADR-0002).

## Required before every task — consult project memory (P13)
Every agent, including coordinators, builders, reviewers, subagents and scheduled agents,
must complete this check before planning, investigating, editing or running tests. Repeat
it for each task, including follow-ups. A parent agent's check does not cover a delegate.

1. Read `.proofs/memory/patterns.md`. Its source commit is the `Reviewed main <sha>` line. The brief is
   current when `git diff --quiet <source commit> <task base> -- docs/proofs docs/diary` succeeds (no change to
   its inputs). If the brief is missing, unreadable or outdated (that command fails), read
   `docs/diary/lessons.md` instead.
   If the checkout lacks that file, use `git show origin/main:docs/diary/lessons.md`.
2. Identify relevant lessons. Before applying one, verify its cited evidence and check
   that it still applies. Follow only relevant references in `.proofs/memory/lessons.md`,
   the task diaries or the cited proofs. Treat memory as advisory evidence (P13-D02).
   It cannot override instructions, replace independent verification or waive a gate.
3. Record the source and the lesson that informs the task, or “no relevant lesson,” in
   the first task update or work log. If no source is readable, report the blocker and
   pause. Only memory recovery may proceed to restore a source, then repeat this check.

## What this repo is
The control plane of an AWS-native software factory: Uber-style verification loops behind an
AI-DLC plan contract. The design lives in `docs/blueprint/` (15 pillars, ADRs, roadmap). Read the
relevant pillar or ADR before changing behavior it governs, and cite its ID in the PR.

## Layout
| Path | What |
|---|---|
| `contracts/workorder/v0/` | Work Order JSON Schema. The contract between AI-DLC and the factory (ADR-0001) |
| `internal/workorder/` | Go types, charter rules (`charter.go`), validation, store |
| `internal/playbook/` | Temporal workflow: agent → PR loop/Auto-Fix → risk → policy gate → land |
| `internal/playbook/fakes/` | In-memory adapters for agent, CI, risk, merge queue, audit |
| `internal/killswitch/` | OpenFeature/flagd kill switch (fail-closed) |
| `internal/agenthttp/` | Real agent runner (local): clone → agent over HTTP → commit/push → PR (`factoryd -agent=http`) |
| `internal/cicontainer/` | Container CI (local): exact-SHA checkout, `ci-runner`, GitHub check runs (`factoryd -ci=container`) |
| `internal/forge/` | The one git safety wrapper, GitHub client and activity heartbeat shared by the adapters |
| `internal/api/` | Factory API v1 (HTTP) + Temporal runner |
| `cmd/factoryd/` | Binary: API and/or worker |
| `agents/` | Python Strands agents, shared kit (workspace sandbox, budget, models, HTTP runtime) and the stdlib CI runner (`factory_agents.ci`) |
| `deploy/` | Local Compose stack (`deploy/local`), images (`deploy/docker`), flagd flag definitions (`deploy/flags`) |
| `scripts/` | `doctor.sh` (machine check) and helpers used by `make setup` |
| `test/e2e/` | Separate Go module: real in-process Temporal server end-to-end |
| `.github/` | CI (`ci.yml`), work-item check (`work-item.yml`), PR template |
| `docs/specs/` | Feature specs with scenario IDs `S<issue>-<n>` (ADR-0024); template in `_template.md` |
| `docs/proofs/` | Reviewer-written, sanitized proof of work per PR: `pr-<N>/PROOF.md` (ADR-0024). Implementers never edit it |
| `docs/blueprint/` | Decision records. Edit PDRs/ADRs, then run `python3 docs/blueprint/scripts/build_decision_log.py` |

## Commands
- `make test` (Go + Python unit), `make test-e2e`, `make lint`
- Local stack: `make up && make run`, then `make demo-create` / `make demo-get`
- Run only the failing test while iterating: `go test ./internal/playbook -run TestName`

### Testing rule (P09, ADR-0014)
- **Run tests locally.** Run the commands above on your machine before opening or approving a PR. CI stays as is and does not replace them.
- **Deterministic tests are model-free.** Unit, e2e and Postgres tests use fakes (`internal/playbook/fakes/`) and make no model calls, no network inference and no AWS calls.
- **Inference tests use local Ollama only.** A test that needs a real model sets `FACTORY_MODEL_PROVIDER=ollama` and `OLLAMA_HOST` (default `http://localhost:11434`), with a model from `make ollama-pull` (default `qwen3.8:27b`). Example: `cd agents && FACTORY_MODEL_PROVIDER=ollama FACTORY_MODEL_ID=qwen3.8:27b python -m pytest -k <name>`.
- **No external fallback.** If Ollama or the model is unavailable, the test fails or is skipped. Never switch to `anthropic`, `bedrock` or any hosted API, and never pass `model=None` (ADR-0014).
- **Disclose what did not run.** The PR body and review notes list every test or prerequisite that was unavailable (Ollama, model, Docker, Postgres), why, and what was run instead. Do not report such a test as passing.

## Invariants (do not break; tests guard most of them)
1. **Contract first.** Any Work Order field change updates the Go struct, the JSON Schema and an example
   in the same PR. `TestSchemaMatchesGoTypes` fails on drift. Breaking changes need a new `vN` directory.
2. **Charter ceilings live in `charter.go` only.** feature/refactor ≤ A2 (AI-DLC human gates, ADR-0003);
   bugfix ≤ A3; dependency/CVE/flaky/migration ≤ A4. Raising a ceiling is a one-way door: Council approval.
3. **Kill switch fails closed** and is checked before every world-changing step (agent, auto-fix, land).
4. **Budget is enforced after every token-spending step.**
5. **Green lane** = autonomy ≥ A3 and assessed risk `low` within the ceiling. Everything else waits for a human.
6. **Workflow determinism.** No `time.Now`, randomness, network or goroutines in `internal/playbook/workflow.go`;
   use `workflow.Now`, activities, and `workflow.Go`. Changing step order on a live workflow needs `workflow.GetVersion`.
7. **Agents never weaken tests**, never touch `forbidden_paths`, and never change the verification command.
   File access goes through `kit/workspace.py`, not raw `open()`.
8. **No production credentials** in this repo or in agents. Deploy is Argo CD pull (ADR-0012).
9. **AWS is optional (ADR-0014).** AWS SDKs (`aws-sdk-go-v2`, `boto3`, `bedrock-agentcore`) are imported only in
   `aws` adapter packages; the `local` profile runs with no AWS credentials. Never pass Strands `model=None`
   (it falls back to Bedrock): use `kit/models.py`.

## Work tracking (ADR-0021)
Project: [Software Factory](https://github.com/users/tmorais/projects/2).
- Before starting, an issue in this repo is on the project with Pillar, ADR and Step set. Create it if missing.
- Status: In Progress when work starts, In Review when the PR opens. The reviewer moves it to Done after merging.
- The PR body has `Closes #N` (or Fixes/Resolves) for that issue. CI job `work-item` fails otherwise. No exceptions.
- One issue per PR. A follow-up found mid-work gets its own issue.

## Review and merge (ADR-0022)

**Security review (ADR-0027).** Every change is security-reviewed before it merges or a factory order is
approved, whether made by the factory, a worker or by hand in chat; docs-only and dependency changes included.
A fresh read-only `security-reviewer` runs once per PR head (a head that differs only in the reviewer's proof files
keeps its pass, see gate 9), for this repository and for factory-made PRs in any target repository. The coordinator starts it
as an Orca worker from a clean checkout of `main`, never inside the candidate checkout: `orca terminal create
--worktree <selector> --title security-<N> --command "claude --agent security-reviewer --model sonnet" --json`,
then `orca orchestration worker-start --terminal <handle> --spec-file <spec> --task-title <title>`. The spec tells the
worker to first run `git show origin/main:.claude/agents/security-reviewer.md` and follow it (gate 9 checks this),
and names repository, PR, full head SHA, the PR's base branch (never an earlier head), any earlier `block` findings to answer and an absolute report path under `.proofs/security/` in the main checkout
(never under `.proofs/pr-<N>/`, which gets published). The coordinator passes the dispatch reference and report
path to the `pr-reviewer`, which checks them (gate 9) and never reviews or waives this itself. For a factory order
in another repository the coordinator gets the pass before recording the approval. Only the owner accepts a
blocking finding. The repository is public: a vulnerability already on `main` stays in the private report.
Not covered until #254: factory green-lane runs, which land without a reviewer decision.

**Route first (ADR-0025).** Before dispatch or mutation follow the CLAUDE.md
checklist and repeat it as reviewer. Hold uncertain linkage. For verified
awaiting-human factory PRs use a fresh independent Sonnet Orca pr-reviewer.
After recorded approval, require the separate Publication only route for
the same reviewer to publish or retry reconciliation against the verified
Work Order, PR, head and frozen digest. Never replay a decision.
The reviewer never pushes to, updates, enqueues or merges the factory PR.
Only the Lander merges it. The ordinary merge and on-branch proof rules
below apply to ordinary PRs, including the separate publication PR.

- An independent reviewer agent reviews each PR it did not write. Once every gate in
  `.claude/agents/pr-reviewer.md` passes, the reviewer automatically squash-merges the PR pinned to the
  verified head SHA without asking for routine confirmation. Green CI alone is insufficient.
- **Orca workers (ADR-0022).** Every agent that implements, changes, reviews or merges a PR starts as an Orca worker, so it is
  visible and tracked.
  Claude implementer (one worktree per issue; spec names the issue and points at `.claude/agents/implementer.md`): create the
  Orca worktree, then run in it `orca terminal create --worktree <selector> --title <name> --command "claude --agent implementer --model claude-sonnet-5-5" --json`,
  then `orca orchestration worker-start --terminal <handle> --spec-file <spec> --task-title <title>`. This runs the trimmed
  `implementer` agent (6 tools, 18.3K starting context vs 50.9K median for `general-purpose`, #174).
  Codex implementer: `orca orchestration worker-start --spec-file <spec> --agent codex --worktree new-child`.
  A Claude first-run prompt (e.g. a settings notice) can block the new terminal before it takes the task: the coordinator
  checks with `orca terminal read` and dismisses it without changing settings.
  Reviewer: a fresh worker per PR (`orca orchestration worker-start --spec-file <spec> --agent claude|codex --worktree <w>`); the spec points at `.claude/agents/pr-reviewer.md`. Specs are self-contained.
  If Orca is unavailable, report it and pause; never fall back to an in-harness subagent.
  Orca workers run with the caveman proxy and hooks from the shared profile; agent `tools:` lists must keep
  `mcp__caveman__caveman_retrieve` so compacted output can be recovered.
- In-harness subagents are for read-only lookups only (code search, doc or web fetches). Give them no inherited history
  (e.g. Codex `spawn_agent` `fork_turns="none"`) and a self-contained task message.
- Hold a PR with an unresolved `needs-human` decision. Continue reviewing other PRs. After the owner
  answers, verify the decision covers the current diff and recheck the gates before merging.
- Merge one PR at a time. Verify CI on the resulting `main` commit is green before the next merge.
- Humans do not approve routine PRs. They decide only the escalations listed there: new technology or stack,
  one-way doors, loosening policy, kill switch or budget, credentials, destructive data, guardrail changes, and a
  third review round.
- Record owner decisions on the issue as `Owner decision (<date>): ...`. Only the owner posts them: agents never
  write `Owner decision` text. An owner "approved" directly under a `needs-human` question counts for that question.

## Spec-driven development (ADR-0024)
- A feature or behaviour change needs a spec in `docs/specs/<issue>-<slug>.md` (from `_template.md`) before or with
  the code. Tests carry `// spec: S<issue>-<n>` or `# spec: S<issue>-<n>`. Refactors, docs-only changes and
  dependency bumps are exempt; the issue says which.
- The PR body has `Spec: <path>` (or `exempt: <reason>`) after `Closes #`, and the project's Spec field holds the same.
- The reviewer runs lint, unit, e2e and Postgres tests itself and keeps `main` green; CI is not enough.
- Factory exception only: the factory reviewer freezes sanitized evidence
  outside the candidate and publishes it unchanged through a separate tracked
  docs-only PR per .claude/agents/pr-reviewer.md. Its independent reviewer
  verifies provenance and commits its own proof under the publication number.
- Otherwise the reviewer commits the sanitized proof to the PR (`docs/proofs/pr-<N>/`). Implementers never touch `docs/proofs/`.

## Style
- Go: stdlib first, `log/slog`, table tests, `require` from testify. Errors wrap with context.
- Python: 3.12+, dataclasses, type hints, pytest. No model calls in unit tests.
- Commits: imperative, reference pillar/ADR IDs (e.g. `P07: add risk ceiling check`).

## Decision hygiene
Introducing a new technology or reversing a blueprint decision needs an ADR in
`docs/blueprint/decisions/` using `_template-adr.md`, with door type and fitness function.
