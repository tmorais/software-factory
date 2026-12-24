# Proof of work: PR #277 (closes #270)

- PR: https://github.com/tmorais/software-factory/pull/277
- Issue: #270, P06 / ADR-0014
- Reviewed head: `459d0aade94b18660c3637d030fa26f835ac5640`
- Merge base: `5befba66c854c91af396e69b3c18f2f45bcf58af` (equal to `main` at review time)
- Date: 2026-12-24 UTC
- Tools: go1.27.5 darwin/arm64; Python 3.14.11 (agents venv); Docker 29.10.2
- Spec: exempt: CI configuration
- Route (ADR-0025): ordinary PR. The local factory lists 17 Work Orders, all for `tmorais/factory-sandbox`; none refers to this repository, PR, branch or issue.
- Memory (P13): `.proofs/memory/patterns.md` was current for `origin/main`; no lesson specific to CI pins. Applied: use the dedicated review database port and count skips.

## Commands (run by the reviewer in a detached worktree at the reviewed head)

| Command | Exit | Result | Seconds (about) |
|---|---|---|---|
| `make setup-agents` | 0 | venv ready | not timed |
| `make lint` (includes the pin check) | 0 | clean | 2 |
| `make test` | 0 | 21 Go packages ok; Python 435 passed | 72 |
| `make test-e2e` | 0 | ok | 15 |
| `make test-pg` (own Postgres rv-pg-277, 127.0.0.1:55277) | 0 | 112 pass, 0 fail, 0 skip | 5 |
| `make test-verify-agent-image` with tags `agent:rv277`, `agent-selfhost:rv277` | 0 | PASS | 176 |
| `go test -count=1 -json ./...` | 0 | 1069 pass, 0 fail, 42 skip | not timed |
| `pytest -q --junitxml` (agents) | 0 | 435 passed, 0 skipped | 37 |
| `scripts/ci-check-aws-containers.sh` on a machine with no AWS block (negative control) | 1 | failed as expected: `sts.amazonaws.com is reachable` | 2 |

The 42 skips are Postgres cases with no DSN in the unit run (pgstore 30, pgaudit 11, lander 1); each passes by name in the `make test-pg` run. The suites ran at the same time; none failed and none was rerun.

## Pins checked against the official repositories (GitHub API, by the reviewer)

| Action | Tag | Commit | Match |
|---|---|---|---|
| actions/checkout | v4.4.0 | `11d5960a326750d5838078e36cf38b85af677262` | yes |
| actions/setup-go | v5.6.0 | `40f1582b2485089dde7abd97c1529aa768e1baff` | yes |
| actions/setup-node | v4.4.0 | `49933ea5288caeca8642d1e84afbd3f7d6820020` | yes |
| actions/setup-python | v5.6.0 | `a26af69be951a213d495a4c3e4e4022e16d87065` | yes |
| docker/setup-buildx-action | v3.12.0 | `8d2750c68a42422c14e847fe6c8ac0403b4cbd6f` | yes |

## Exempt: CI configuration. Behaviours verified

| Behaviour | Evidence |
|---|---|
| Every action is pinned, and an unpinned one fails a check | `scripts/check-action-pins.sh` in `make lint`; `TestCheckActionPins` (`scripts/action_pins_test.go`) passed |
| Checkouts keep no credentials | all seven checkouts, including `security`, set `persist-credentials: false` |
| AWS blocked in containers and builds | CI logs of `compose-demo`, `images` and `egress` show both AWS hosts blocked on the default network, a user-defined network and in an image build |
| The container check fails when AWS is reachable | negative control above |
| Changes from #286 and #311 survive the merge | `security` job, concurrency block and push-only `agent-image` present |
| `security` needs no container check | `scripts/security_scan.py` starts no container and builds no image; the job has the host block |

## CI on the reviewed head

All pass: go, agents, compose-demo, images, egress, security ([run 51478504981](https://github.com/tmorais/software-factory/actions/runs/51478504981)); work-item. `agent-image` is push-only and was skipped; it must pass on `main` after the merge.

Job seconds, this head against the two latest `main` push runs before it:

| Job | This head | `main` | Container check step |
|---|---|---|---|
| go | 206 | 234, 270 | none |
| agents | 64 | 70, 65 | none |
| compose-demo | 146 | 99, 120 | 27 |
| images | 130 | 96, 109 | 22 |
| egress | 162 | 166, 160 | 25 |
| security | 191 | 196, 171 | none |

The increase in `compose-demo` and `images` is the new check; the longest PR job is unchanged in order of magnitude and stays under the 360 s objective. No follow-up is needed for this; the factory CI wait against `agent-image` is already #282.

## Owner approval

`.github/workflows/` is a guardrail path. The owner replied "approved" directly under the specific question on #270 ([question](https://github.com/tmorais/software-factory/issues/270#issuecomment-7992550143), [answer](https://github.com/tmorais/software-factory/issues/270#issuecomment-7992853241)). Its four items (pins, checkout credentials, AWS guard for builds and containers, unpinned-action check) cover the diff.

## Gates

| # | Gate | Result | Evidence |
|---|---|---|---|
| 1 | Base and link | pass | Base `main`; closes only #270; project item has Pillar P06, ADR-0014, Step ci-hardening, Spec exempt; no other proof files |
| 2 | CI | pass | All checks above green on the reviewed head |
| 3 | Scope | pass | Workflow, pin check and its test, AWS guard scripts, Makefile lint line and the matching doc |
| 4 | Invariants | pass | No change to kill switch, budget, charter, workflow code, policies or verification command; no test weakened |
| 5 | Decision hygiene | pass | No new technology; decisions directory untouched |
| 6 | Suites | pass | Table above |
| 7 | Spec match | pass | Exempt: CI configuration |
| 8 | Hygiene | pass | No secrets or binaries; change commits cite P06 ADR-0014; the others are merges of `main` |
| 9 | Security (ADR-0027) | pass | See below |

## Security gate

- Dispatch `ctx_3efdf382ff26` (task `task_30d5eef8dbc8`): succeeded, `claude/claude-sonnet-5-6`, a separate worker from the reviewer and implementer.
- Verdict `pass` for head `459d0aade94b18660c3637d030fa26f835ac5640`, merge base `5befba66c854c91af396e69b3c18f2f45bcf58af`; findings on the change: critical 0, high 0, medium 0, low 1.
- Transcript: loaded its definition from `origin/main` first, then read the full 311-line diff. Orca clips long tool output, so completeness of the read was confirmed in that worker's local session record.
- clean checkout: not verifiable. Its workspace HEAD is `5befba66` and its reflog never shows the reviewed head; no other dispatch used its terminal.
- All Runs searched: no other security review of this PR on any head.
