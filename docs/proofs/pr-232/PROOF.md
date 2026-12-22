# Proof of work: PR #232 (issue #231)

| Field | Value |
|---|---|
| PR | #232, `P03 ADR-0025: make the implementer prompt match the work class` |
| Issue | #231 (P03, ADR-0025, step self-hosting) |
| Reviewed SHA | `2bc4c71044beb735b7137196495fcf0c4d623db1` |
| Merge base | `027cb115d5b4451cbbb7ada60893a018900c8fd2` (main at review time) |
| Date (UTC) | 2026-12-22 |
| Toolchain | go1.27.5 darwin/arm64; `python3` 3.15.3 (agents venv 3.14.11); Docker 29.10.2 |
| Route | Ordinary PR: factory Work Order list `items: []` (HTTP 200, store-backed), head and `Closes #231` match, no `needs-human` label, review or comment before this one |

## Commands (run by the reviewer at the reviewed SHA)
| Command | Exit | Result | Duration |
|---|---|---|---|
| `make setup-agents` | 0 | installed | not timed |
| `make lint` | 0 | gofmt and go vet clean | 2s |
| `make test` | 0 | Python 230 passed; Go packages ok | 44s |
| `go test -count=1 -json ./...` | 0 | 853 passed, 42 skipped, 0 failed (tests and subtests) | not timed |
| `make test-e2e` | 0 | ok; `-json` run: 4 passed, 0 skipped | 13s |
| `make test-pg` (`rv-pg-232`, port 55232) | 0 | 112 `--- PASS`, 0 SKIP, 0 FAIL | 6s |

The 42 Go skips are the Postgres cases run without a DSN (30 `pgstore`, 11 `pgaudit`, 1 `lander`); `make test-pg` ran
those packages with a DSN and skipped none. `make lint`, `make test`, `make test-e2e` and `make test-pg` ran
concurrently; none failed, so none was rerun. Committed logs are trimmed to the last 300 lines plus every `FAIL`,
`SKIP` or `panic` line.

## Spec trace (docs/specs/231-class-prompt.md)
| Scenario | Given / When / Then | Test (`agents/tests/test_class_prompt.py`) | Result |
|---|---|---|---|
| S231-1 | dependency-upgrade order / prompt built, both modes / equals previous text | `test_dependency_upgrade_prompt_is_unchanged`:36 | pass |
| S231-2 | each v0 class / prompt built / role names class, goal as tabled, no dependency wording elsewhere | `test_every_contract_class_has_a_goal`:48, `test_role_and_goal_follow_the_class`:54 | pass |
| S231-3 | each class / either mode / all rules present | `test_rules_hold_for_every_class`:65 | pass |
| S231-4 | unknown class / invoked by default or `implement` / bad payload naming the class, no model | `test_unknown_class_is_refused`:77 | pass |

## Independent checks
- Built all 14 prompts (7 classes, 2 modes) from `origin/main` and from the reviewed SHA with the same orders.
  `dependency-upgrade` is identical in both modes. For every other class only line 0 (role) and line 2 (goal) differ.
- Orders carrying sentinel intent, plan summary and verification command: none reached either prompt. The only newly
  interpolated order value is `work_class`, and it must be a `GOALS` key before formatting.
- Removing the early `system_prompt(wo)` call from `handler.py` fails both `test_unknown_class_is_refused` cases
  (31 others pass); restored afterwards. The call only formats a string and runs before the workspace, model
  configuration or model exists.
- Unknown class: `UnsupportedWorkOrder` (a `ValueError`) → `PayloadError` → 400 → `NonRetryable("AgentRejected")`
  (`internal/agenthttp/runner.go`).

## CI on the reviewed SHA
All green: `go`, `agents`, `egress`, `images`, `compose-demo`
(https://github.com/tmorais/software-factory/actions/runs/50978291987) and `work-item`
(https://github.com/tmorais/software-factory/actions/runs/50978291819).

## Gates
| # | Gate | Result | Evidence |
|---|---|---|---|
| 1 | Base and link | pass | base `main`; closes only #231; Pillar, ADR, Step set; `Spec:` matches the project field |
| 2 | CI | pass | six checks green on the reviewed SHA |
| 3 | Scope | pass | prompt, its handler check, one test file, the spec; redesign (#208) untouched |
| 4 | Invariants | pass | no contract, charter, kill switch, budget, workflow or policy change; only new tests |
| 5 | Decision hygiene | pass | no new technology, no reversed decision |
| 6 | Full suite | pass | table above |
| 7 | Spec match | pass | S231-1 to S231-4 covered |
| 8 | Hygiene | pass | no secrets or binaries; commit cites P03 ADR-0025 |

## Not run and not proven
- No model was called (Ollama or hosted). Nothing here shows that a model does better work with these goals; that
  needs the golden-set comparison in #208. The PR body says the same.
- `make test-console` and a local Compose run: no console, image or deploy files changed; CI `compose-demo` is green.
