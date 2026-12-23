# Proof of work: PR #295 (closes #258)

| Field | Value |
|---|---|
| PR | #295 P06 ADR-0024: golden evaluation tasks and runner for the factory's agent |
| Issue | #258 (project: Pillar P06, ADR-0024, Step golden-first) |
| Spec | [docs/specs/258-golden-tasks.md](../../specs/258-golden-tasks.md) |
| Reviewed SHA | `28105fd81211fb8062c0d3a1c0ba72d3363a31ce` |
| Merge base | `0f7735a7c6777eaf718db4c76aabeac2fdd9d2d1` (main at review time) |
| Date (UTC) | 2026-12-23 |
| Toolchain | go1.27.5 darwin/arm64, Python 3.15.3, Docker 29.10.2 |
| Route | ordinary: no Work Order targets this repository (factory API read: 17 orders, all on the sandbox) |
| Status | gates 1-9 pass; **merge held for an owner decision** (credential handling, see below) |

## Commands (run by the reviewer, detached worktree at the reviewed SHA)

| Command | Exit | Result | Duration |
|---|---|---|---|
| `make setup-agents` | 0 | | |
| `make lint` | 0 | gofmt and go vet clean | 1 s |
| `make test` | 0 | Go packages ok (some cached); 330 Python tests passed | 52 s |
| `go test -count=1 -json ./...` | 0 | 912 pass, 0 fail, 42 skip (all Postgres tests, run by `make test-pg`) | |
| `make test-e2e` | 0 | ok | 12 s |
| `make test-pg` (own `rv-pg-295`) | 0 | 0 skip, 0 fail | 3 s |
| `pytest agents/tests/test_golden_tasks.py -v` | 0 | 42 passed | 12 s |
| Trial merge with PR #262 head `6ec754f` (not pushed), `pytest` | 0 | 354 passed | 33 s |
| Reviewer container smoke (own image tag, fake model, no real model call) | 0 | 10/10 reference solutions pass, 10/10 untouched trees fail the hidden checks | |

Also checked in containers with a dummy key: the agent attempt completes, its deadline ends it, SIGTERM to a
runner removes its container, and a network with a second container is refused. The documented evals Compose file
was started with the existing local egress image (not rebuilt): the runner accepted its network, the configured
model host answered and another host was refused.

## Spec trace (tests in `agents/tests/test_golden_tasks.py`)

| Scenario | Then | Test line(s) | Result |
|---|---|---|---|
| S258-1 solvable set | start tree passes visible and fails hidden; reference passes both | 125, 135 | pass |
| S258-2 hidden out of reach | no hidden or solution content reaches the agent; returned tree untrusted | 145, 375 | pass |
| S258-3 one record per task | every field, no agent text | 163, 182, 189, 322, 328 | pass |
| S258-4 visible retry only | next attempt gets the output, remaining budget and last tree | 163 | pass |
| S258-5 spend and time limits | cap, budget stop, timeout, signals | 259, 270, 281, 287, 298, 316, 322, 341, 354 | pass |
| S258-6 paid runs explicit | refuses without `--paid` and `FACTORY_MODEL_ID` | 365 | pass |
| S258-7 API key | on stdin only, not in container configuration, not given to checks | 201, 233 | pass |
| S258-8 network | refuses anything but the proxy | 250 | pass |

A budget stop is reported as `budget`, apart from `failed`, with both costs. Reviewer run (fake Haiku 5.5, two
60K prompts over a 0.02 budget): `result=budget, cost_usd=0.0605, list_usd=0.0121`. The budget tests assert
`cost_usd` only.

## Task checks

- Fairness: the runner gives each model the same start tree, prompt, tools, limits and checks.
- Real handler: `evals/attempt.py` calls `handler.handle` and only wraps `build_model` and `build_agent` (key
  hand-over, budget stop, usage capture). Prompt and tools are not copied.
- PR #262: the runner and its tests work with that head merged.
- Earlier merge review (head `074d0788`): the test conflict with #262, the unstated whitespace rule and the
  floating-point tie in the median check are fixed.

## CI on the reviewed SHA (all pass)

agent-image, agents, compose-demo, egress, go, images:
https://github.com/tmorais/software-factory/actions/runs/51358825245
work-item: https://github.com/tmorais/software-factory/actions/runs/51358825295

## Gates

| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base main, closes only #258, project fields and Spec set, PR body `Spec:` line |
| 2 CI | pass | all 7 checks green on the reviewed SHA |
| 3 Scope | pass | evals package, task data, its tests, one Compose file, how-to and spec; all for #258 |
| 4 Invariants | pass | no contract, charter, kill switch, workflow, policy or existing test change; no AWS import |
| 5 Decision hygiene | pass | no new technology; decision log untouched |
| 6 Full suite | pass | table above |
| 7 Spec match | pass | S258-1 to S258-8 traced |
| 8 Hygiene | pass | no secrets or binaries in the diff; commits cite pillar or ADR (merge commits aside) |
| 9 Security | pass | dispatch `ctx_3b77319b2cc2` (Claude Sonnet), verdict pass on the reviewed head: 0 critical, 0 high, 0 medium, 4 low. All findings of the earlier block on `074d0788` reported fixed. Definition loaded from origin/main; whole diff read. clean checkout: not verifiable |

## Escalation

The reviewer rules escalate a PR that adds or handles credentials. This runner reads the model API key from the
operator's environment and passes it to the agent container (S258-7). No owner comment on #258 covers that, so the
owner decides before the merge.

## Non-blocking follow-ups

- `evals/attempt.py` defines `_counts` twice.
- On rows with an estimated cost, `list_usd` is raised to `cost_usd` but only the charged column is marked
  `(est.)`; do not compare list prices on those rows (#251).

## Memory (P13)

`.proofs/memory/patterns.md` outdated (inputs changed since f1b7e4a); used `docs/diary/lessons.md`. Relevant: check
database skips; the 42 Go skips are covered by `make test-pg`.

## Not run

No real model or API call. Logs are trimmed to the last 300 lines plus every FAIL, SKIP or panic line.
