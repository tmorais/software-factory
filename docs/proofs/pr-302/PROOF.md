# Proof of work: PR #302 (closes #291)

- PR: https://github.com/tmorais/software-factory/pull/302
- Issue: #291, P07 / ADR-0004 (also ADR-0008)
- Reviewed head: `5e81798725af39d37a8d76401a313511a7cfb141`
- Merge base: `6b56528be95d0ee9ea0d7ace9d67f58f5d16ffe7` (equal to `main` at review time)
- Date: 2026-12-24 UTC
- Tools: go1.27.5 darwin/arm64; Python 3.15.3 (system); Docker 29.10.2
- Spec: docs/specs/291-lander-slot-wait.md
- Route (ADR-0025): ordinary PR. No Work Order targets this repository; closes only #291.
- Memory (P13): the brief was outdated, so `docs/diary/lessons.md` was used: do not let Postgres skips stand, repeat race checks, use the dedicated review database port.
- Logs are trimmed to the last 300 lines plus every `FAIL`, `SKIP` or `panic` line. Raw logs stay local.

## Commands (run by the reviewer in a detached worktree at the reviewed head)

| Command | Exit | Result | Seconds |
|---|---|---|---|
| `make setup-agents` | 0 | venv ready | not timed |
| `make lint` | 0 | clean | 2 |
| `make test` | 0 | Go packages ok; Python 435 passed | 63 |
| `make test-e2e` | 0 | ok | 14 |
| `make test-pg` (own Postgres rv-pg-302, 127.0.0.1:55302, stopped after) | 0 | 118 pass, 0 fail, 0 skip | 5 |
| `go test -race -count=20 -v ./internal/lander/` (same Postgres) | 0 | 1180 pass, 0 fail, 0 skip | 34 (package) |
| `go test -count=1 -json ./...` (no database) | 0 | 1069 pass, 0 fail, 48 skip, all "FACTORY_TEST_PG_DSN not set" (run by `make test-pg`) | not timed |
| `pytest -q --junitxml` (agents) | 0 | 435 passed | 36 |

`lint`, `unit`, `e2e` and `pg` ran at the same time.

Extra probes (scratch copy, not part of the PR):
- New tests against `locker.go` from `main`: 3 fail (waiters block repo B, cancelled waiter, full-pool error). The other `PGLocker` tests are guards, not reproductions.
- Mutant that returns the session to the pool when the try query errors: not caught by the cancellation race test (3 runs). pgx destroys a connection closed by cancellation on `Release`, so this path is hard to tell apart there. Not a defect in the PR.

## Spec trace

| Scenario | Given / When / Then | Test (`internal/lander/locker_wait_pg_test.go`) | Result |
|---|---|---|---|
| S291-1 | pool of 4, holder and three waiters on A / acquire B / succeeds promptly | `TestPGLockerWaitersDoNotBlockOtherRepos` :51 | pass |
| S291-2 | held slot / waiter cancelled, or cancel races with a free slot / returns, nothing acquired, slot free | `TestPGLockerCancelledWaiterHoldsNothing` :72, `TestPGLockerCancellationNeverLeaksTheLock` :102 | pass |
| S291-3 | contenders on two pools / acquire and release repeatedly / at most one holder | `TestPGLockerOneHolderPerRepoUnderContention` :117 | pass |
| S291-4 | holder session terminated / another process waits / gets the slot, old release safe | `TestPGLockerTerminatedHolderFreesSlot` :151 | pass |
| S291-5 | pool full of holders / acquire reaches deadline / error names the limit, `Lander` keeps it | `TestPGLockerFullPoolNamesTheLimit` :168 | pass |

## Locking review

- A lock is granted only when the try query returns true; that connection stays in the release closure. A false result returns the connection to the pool; a query error destroys the session.
- Cancelled or timed-out try: the session is closed; the race test covers 200 cancellation offsets.
- Full pool: `Pool.Acquire` waits to the deadline, then the unwrapped error reaches `Lander`. A holder unlocks on its own connection, so a full pool cannot block a release. The lander pool is separate from the store and audit pools.
- Dead holder connection: Postgres frees the lock; the old release fails its unlock and destroys the session.

## CI on the reviewed head

All required checks pass: agents, compose-demo, egress, go, images, security ([run 51499937303](https://github.com/tmorais/software-factory/actions/runs/51499937303)); work-item ([run 51499953283](https://github.com/tmorais/software-factory/actions/runs/51499953283)). `agent-image` is skipped on pull requests; the diff does not touch it.

## Gates

| # | Gate | Result | Evidence |
|---|---|---|---|
| 1 | Base and link | pass | Base `main`; closes only #291; project item has Pillar P07, ADR-0004, Step Hardening; PR body and Spec field name the spec; no other proof files |
| 2 | CI | pass | All checks above green on the reviewed head |
| 3 | Scope | pass | Locker, its tests, spec, one README sentence |
| 4 | Invariants | pass | No change to workflow, kill switch, budget, charter, policies, workflows or verification command; no existing test changed |
| 5 | Decision hygiene | pass | No new technology; decisions directory untouched; arrival order not implemented, reason in the spec as the issue allows |
| 6 | Suites | pass | Table above |
| 7 | Spec match | pass | All five scenarios tagged and passing; the issue requires a spec, which its project item links by path (the issue body does not repeat the path) |
| 8 | Hygiene | pass | No secrets or binaries; commits cite P07 or ADR-0004; the merge commit is a clean merge of `main` (empty remerge diff) |
| 9 | Security (ADR-0027) | pass | Below |

## Security gate

- Dispatch `ctx_d51eb92f5244` (task `task_13661552e5d7`): succeeded, `claude/claude-sonnet-5-6`, a separate worker from the reviewer and implementer.
- Verdict `pass` for head `5e81798725af39d37a8d76401a313511a7cfb141`, merge base `6b56528be95d0ee9ea0d7ace9d67f58f5d16ffe7`; findings on the change: critical 0, high 0, medium 0, low 0.
- Transcript: loaded its definition from `origin/main` first, then read the whole 401-line diff.
- clean checkout: not verifiable. Its workspace HEAD is `6b56528b` and its reflog never shows the reviewed head; no earlier dispatch used its terminal.
- All Runs searched: no other security review of this PR on any head.
