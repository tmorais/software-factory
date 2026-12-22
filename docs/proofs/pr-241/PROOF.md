# Proof of work: PR #241

- PR: https://github.com/tmorais/software-factory/pull/241, closes #240
- Reviewed SHA: `356efb52152644c59d1582b72d63b8c675611578` (update-branch merge of `937ccb334326f2af04d8f95ba1e27367a9521e76` with main; PR diff identical apart from blob index lines)
- Merge base: `c4e1a24256d0afef7e29ce221e21466c46871d1c`
- Date: 2026-12-22 (UTC)
- go version go1.27.5 darwin/arm64; Python 3.15.3 (agent venv: Python 3.14.11); Docker version 29.10.2, build 57d3ebd
- P13 memory: `docs/diary/lessons.md` (nightly brief stale). Applied "Separate JSON counts" and "Database skips revisited".
- Route (ADR-0025): ordinary PR. Fresh read of the local factory listed 4 Work Orders, all targeting `tmorais/factory-sandbox`; none links to this repo, PR, branch or head.

## Commands

| Command | Exit | Counts | Duration |
|---|---|---|---|
| `make setup-agents` | 0 | setup only | not timed |
| `make lint` | 0 | gofmt and go vet clean | 2 s |
| `make test` | 0 | Go packages ok; Python 232 passed | 37 s |
| `make test-e2e` | 0 | package ok | 12 s |
| `make test-pg` (rv-pg-241, port 55241) | 0 | 3 packages ok | 4 s |
| `go test -count=1 -json ./...` | 0 | 893 pass, 0 fail, 42 skip (database cases) | separate count run |
| same in `test/e2e` | 0 | 4 pass, 0 fail, 0 skip | separate count run |
| `pytest -q -rs --junitxml` | 0 | 232 passed, 0 skipped | separate count run |
| test-pg with `-json` | 0 | 112 pass, 0 fail, 0 skip | separate count run |

All 42 tests skipped in the unit run passed in the Postgres run (set difference is empty). No suite was rerun for failure.
Logs here are trimmed to the last 300 lines plus every FAIL, SKIP or panic line.

## Tool load proof (headless sessions)

Command, run once in a detached worktree at each ref, prompt on stdin:

`claude --agent pr-reviewer --model claude-sonnet-5-6 -p --output-format stream-json --verbose --permission-mode default --allowedTools mcp__codegraph__codegraph_explore --disallowedTools Bash`

`--disallowedTools Bash` was added so the session could not reach GitHub. Both worktrees had a `.codegraph/` index.

| Ref | codegraph MCP server | init `tools` | Result |
|---|---|---|---|
| `356efb5` (PR head) | connected | Read, Grep, Glob, mcp__caveman__caveman_retrieve, **mcp__codegraph__codegraph_explore** | one `tool_use` of `mcp__codegraph__codegraph_explore` (query `stage_proof`, projectPath = that worktree); non-error `tool_result`, 2702 chars, containing `def stage_proof(pr: int, head: str, ...)` from `scripts/factory_proof.py` lines 170-186; answer `scripts/factory_proof.py:170`; no permission denials |
| `c4e1a24` (origin/main, control) | connected | Read, Grep, Glob, mcp__caveman__caveman_retrieve | no `tool_use`; the session said it has no `codegraph_explore` tool |

Raw stream output stays local because it can contain private harness context.

## Spec trace

exempt: agent harness configuration. Verified behaviours:

| Behaviour | Evidence |
|---|---|
| `pr-reviewer` sessions get the CodeGraph tool | headless sessions above |
| `mcp__caveman__caveman_retrieve` retained | init tools at PR head |
| Note says CodeGraph is navigation only, with projectPath at the reviewed worktree | diff of `.claude/agents/pr-reviewer.md` (+3/-1, only changed file) |

## Owner approval (guardrail)

- PR comment 7950761729, "Approve", directly under the needs-human question (comment 7949307073, reviewed head 937ccb3).
- Issue #240 comment 7950785021: owner decision dated 2026-12-22, "Approve".
- Neither carries an agent marker; both were posted through the owner account. The diff is unchanged since the approval.

## CI on the reviewed SHA

| Check | Result | Run |
|---|---|---|
| go | success | https://github.com/tmorais/software-factory/actions/runs/51133696331/job/157910827880 |
| agents | success | https://github.com/tmorais/software-factory/actions/runs/51133696331/job/157910828068 |
| compose-demo | success | https://github.com/tmorais/software-factory/actions/runs/51133696331/job/157910827798 |
| images | success | https://github.com/tmorais/software-factory/actions/runs/51133696331/job/157910827014 |
| egress | success | https://github.com/tmorais/software-factory/actions/runs/51133696331/job/157910828399 |
| work-item | success | https://github.com/tmorais/software-factory/actions/runs/51133696259/job/157910828508 |

## Gates

| # | Gate | Result | Evidence |
|---|---|---|---|
| 1 | Base and link | pass | base main; closes only #240; project item has Pillar P12, ADR-0022, Step reviewer-codegraph, Spec exempt; no proof files from the implementer |
| 2 | CI | pass | six checks green on 356efb5 |
| 3 | Scope | pass | one file, the two changes #240 asks for |
| 4 | Invariants | pass | no code, contract, policy or test change; gates and escalations unchanged; guardrail edit covered by the owner approval |
| 5 | Decision hygiene | pass | CodeGraph already listed for the implementer agent; decision log untouched |
| 6 | Full suite | pass | table above |
| 7 | Spec | pass (exempt) | issue and PR state exempt: agent harness configuration |
| 8 | Hygiene | pass | no secrets or binaries; change commit cites P12 ADR-0022 (the other commit is GitHub's update-branch merge) |
