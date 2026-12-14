# Spec 59: reviewer parallel safety, sanitize before commit, owner-only decisions

| Field | Value |
|---|---|
| Issue | #59 |
| Pillar / ADR | P13 / ADR-0022, ADR-0024 |
| Status | Approved |

## Problem
Parallel reviewer runs collided on one fixed Postgres port (55432) and container name. A reviewer also pushed a
proof commit before running the sanitizer (PR #57), and a test log carried a DSN password. Separately, all agents
post through the owner's GitHub account, so an agent could be mistaken for the owner when a guardrail change needs
an `Owner decision`.

## Scope
- **In:** per-PR Postgres port and container (`scripts/reviewer-pg.sh`), `COMPOSE_PROJECT_NAME=rv<N>` for live
  Compose runs, a sanitize, `--check`, verify chain as a precondition of the proof commit, `make test-pg` logging
  host:port only, and the owner-decision rule in `pr-reviewer.md` and `AGENTS.md`.
- **Out:** changing the sanitizer rules, CI workflows, or the Go test helpers (they never log the DSN).

## Contract interfaces
- `scripts/reviewer-pg.sh port|start|stop <N>`. Exit 0 ok, 2 usage, 3 port or name taken, 4 not ready.
- Port is `55000 + (N % 1000)`; container is `rv-pg-<N>`, labelled `sf.reviewer-pg=<N>`.
- `make test-pg` prints `test-pg: Postgres at <host:port>` and no DSN.

## Scenarios
### S59-1: port derived from the PR number
- **Given** a PR number N
- **When** `reviewer-pg.sh port N` runs
- **Then** it prints `55000 + (N % 1000)` (59 gives 55059, 1234 gives 55234)
- **Test level:** unit (Python, `agents/tests/test_reviewer_parallel_safety.py`)

### S59-2: busy port fails clearly, never stops another container
- **Given** the derived port or the name `rv-pg-<N>` is already in use
- **When** `reviewer-pg.sh start N` runs
- **Then** it exits 3 with a clear message and issues no `stop`, `rm`, `kill` or `run`; `stop` only targets a
  container matching both the name and the `sf.reviewer-pg` label
- **Test level:** unit, with a fake `docker`

### S59-3: sanitize gate blocks a commit when residue remains
- **Given** proof files with residue (or an unsanitized secret)
- **When** the chain `sanitize && --check && echo COMMIT` runs
- **Then** it exits non-zero and never reaches the commit step; clean files reach it
- **Test level:** unit, with fixture files and `scripts/sanitize_proof.py`

### S59-4: the DSN is never logged
- **Given** `PG_DSN` holds credentials
- **When** `make test-pg` runs
- **Then** the output contains host:port but no password and no `postgres://`
- **Test level:** unit, with a fake `go`

### S59-5: owner-decision rule (review checklist)
- **Given** a guardrail PR that cites an `Owner decision`
- **When** the reviewer checks the closed issue
- **Then** only an owner-authored comment that is not an agent comment counts; an "approved" directly under a
  `needs-human` question counts for that question; a bare "approved" escalates; agents never write the text
- **Test level:** review checklist (documented behaviour in `.claude/agents/pr-reviewer.md`, untestable in code)

## Non-functional
Logs carry host:port only. The script never touches containers it did not start. Local only; no AWS.

## Open questions
None.
