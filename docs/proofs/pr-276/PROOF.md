# Proof of work: PR #276 (closes #269)

- PR: https://github.com/tmorais/software-factory/pull/276
- Issue: #269, P07 / ADR-0014
- Reviewed head: `9f334ed155aa843a5a91b995dab9bae7541881f3`
- Merge base: `fdef8f3c20874133443a2d413fad98a8f00f643c` (equal to `main` at review time)
- Date: 2026-12-23 UTC
- Tools: go1.27.5 darwin/arm64; Python 3.14.11 (agents venv); Docker 29.10.2
- Spec: docs/specs/269-adapter-combinations.md
- Route (ADR-0025): ordinary PR. No Work Order for this repository, PR number, branch or issue.
- Memory (P13): the brief was outdated, so `docs/diary/lessons.md` was used: count Go results from JSON, do not let Postgres skips stand, use the dedicated review database port.

## Commands (run by the reviewer in a detached worktree at the reviewed head)

| Command | Exit | Result | Seconds |
|---|---|---|---|
| `make setup-agents` | 0 | venv ready | not timed |
| `make lint` | 0 | clean | 5 |
| `make test` | 0 | Go packages ok; Python 394 passed | 68 |
| `make test-e2e` | 0 | ok | 18 |
| `make test-pg` (own Postgres rv-pg-276, 127.0.0.1:55276) | 0 | 112 pass, 0 fail, 0 skip | 8 |
| `go test -count=1 -json ./...` | 0 | 940 pass, 0 fail, 42 skip | 31 |
| `pytest -q --junitxml` (agents) | 0 | 394 passed | 35 |

The 42 skips are the Postgres cases that have no DSN in the unit run (pgstore 30, pgaudit 11, lander 1). Each one passes by name in the `make test-pg` run. Logs longer than 300 lines are trimmed to the last 300 plus every FAIL, SKIP or panic line. The suites ran at the same time; no test failed and none was rerun.

Extra check: the built binary, with an empty environment and closed dependency ports, got past the adapter check for the binary defaults, the self-hosting values, the README recipe and the console demo flags (each then stopped at the Temporal dial). It refused `FACTORY_LANDER=github` alone, naming both settings, and with only `FACTORY_RISK=rules` added, naming CI.

Not run: the factory stack was not started and no Work Order was submitted. No model was called. The operator's local `.env` was not read; one with `FACTORY_LANDER=github` now also needs `FACTORY_RISK=rules` and `FACTORY_CI=container`.

## Spec trace

| Scenario | Given / When / Then | Test (`cmd/factoryd/adapters_test.go`) | Result |
|---|---|---|---|
| S269-1 | real merge, container CI / risk not rules / refused, names the risk setting | `TestCheckAdaptersRealMerge` :27 | pass |
| S269-2 | real merge, rules risk / CI not container / refused, names the CI setting | `TestCheckAdaptersRealMerge` :27 | pass |
| S269-3 | complete real set / http or hybrid, either policy / accepted | `TestCheckAdaptersRealMerge` :27 | pass |
| S269-4 | incomplete set by flag or env / process starts / exits non-zero first | `TestAdapterRefusalAtStartup` :65 | pass |
| S269-5 | fake merge / any CI, risk, policy / accepted | `TestCheckAdaptersFakeMerge` :53 | pass |
| S269-6 | documented profiles / settings checked / all pass | `TestDocumentedProfilesPassAdapterCheck` :114 | pass |

## CI on the reviewed head

All pass: agent-image, agents, compose-demo, egress, go, images, security ([run 51454119698](https://github.com/tmorais/software-factory/actions/runs/51454119698)); work-item ([run 51454119853](https://github.com/tmorais/software-factory/actions/runs/51454119853)).

## Gates

| # | Gate | Result | Evidence |
|---|---|---|---|
| 1 | Base and link | pass | Base `main`; closes only #269; project item has Pillar P07, ADR-0014, Step adapter-combinations; PR body and Spec field name the spec; no other proof files |
| 2 | CI | pass | All checks above green on the reviewed head |
| 3 | Scope | pass | Startup check, its test, help and doc text, spec. The issue names rules risk; also requiring container CI is stated in the spec, so a real merge never re-verifies with fake CI |
| 4 | Invariants | pass | Only tightens startup; no change to kill switch, budget, charter, workflow, policies or verification command; Makefile and Compose edits are help and comment text; no existing test changed |
| 5 | Decision hygiene | pass | No new technology; decisions directory untouched |
| 6 | Suites | pass | Table above |
| 7 | Spec match | pass | All six scenarios tagged and passing; the issue requires a spec, which its project item links by path (the issue body does not repeat the path) |
| 8 | Hygiene | pass | No secrets or binaries; the change commit cites P07 ADR-0014; the other commit is a clean merge of `main` (empty remerge diff) |
| 9 | Security (ADR-0027) | pass | See below |

## Security gate

- Dispatch `ctx_1aee303f21aa` (task `task_2ca8e93971b7`): succeeded, `claude/claude-sonnet-5-6`, a separate worker from the reviewer and implementer.
- Verdict `pass` for head `9f334ed155aa843a5a91b995dab9bae7541881f3`, merge base `fdef8f3c20874133443a2d413fad98a8f00f643c`; findings on the change: critical 0, high 0, medium 0, low 0.
- Transcript: loaded its definition from `origin/main` first, then read all 390 lines of the full diff.
- clean checkout: not verifiable. Its workspace HEAD is `fdef8f3c` and its reflog never shows the reviewed head or the earlier head; no earlier dispatch used its terminal.
- All Runs searched: no other security review of this PR on any head.
