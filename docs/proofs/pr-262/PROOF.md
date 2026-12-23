# Proof of work: PR #262 (closes #256): changes requested

| Item | Value |
|---|---|
| Reviewed SHA | `6fa442ce72167dd531cb85e5dee6a4f5f06cd99f` |
| Merge base | `f1b7e4afd1dc48da0a2b960680551bfb5fffd084` |
| Date | 2026-12-23 (UTC) |
| Toolchain | go1.27.5 darwin/arm64, Python 3.15.3 (test venv: 3.14), Docker 29.10.2 |
| Verdict | **changes requested** (not merged) |

Memory (P13): source `.proofs/memory/patterns.md`, reviewed main f1b7e4a, fresh. Lessons used: record each suite's
exit status separately; take Go counts from a separate `go test -count=1 -json` run.

Route (ADR-0025): ordinary. Live head and branch match the dispatch, the PR closes only #256, and a read-only query of
the factory order table found 12 orders, all for `tmorais/factory-sandbox`, none mentioning this repo, PR or issue.

## Blocking finding: concurrent `edit_file` calls silently lose edits

`agents/src/factory_agents/kit/workspace.py` `Workspace.edit` reads the file, then rewrites it, with no lock.
`build_agent` (`agents/src/factory_agents/dependency_upgrader/agent.py`) keeps the Strands default
`ConcurrentToolExecutor`, which runs sync tools of one turn in threads. Two edits to one file in one turn both
return `edited <path>` while only one survives: 164 of 200 trials through `build_agent` with a stub model (173 of 200
with a bare `Agent`). Concurrent reads of the
half-written file also give false `old text not found`. See `race.log`.

What satisfies the gate: pass `tool_executor=SequentialToolExecutor()` in `build_agent` (recommended: 0 of 200 lost
in the same probe with a bare `Agent`; it also stops `write_file` or `verify` running alongside an edit). A lock
instead would have to cover `edit_file`, `write_file` and `verify`. Add a regression test that drives two `edit_file`
calls in one turn through `build_agent`, and state the behaviour in spec 256.

## Commands

| Command | Exit | Result | Duration |
|---|---|---|---|
| `make setup-agents` | 0 | installed | not timed |
| `make lint` | 0 | pass | 2 s |
| `make test` | 0 | Python 278 passed, 0 skipped; Go packages ok | 40 s |
| `make test-e2e` | 0 | `test/e2e` ok | 13 s |
| `make test-pg` (`rv-pg-262`, port 55262) | 0 | 112 pass, 0 fail, 0 skip | 4 s |
| `go test -count=1 -json ./...` (counts) | 0 | 899 pass, 0 fail, 42 skip (30 `pgstore`, 11 `pgaudit`, 1 `lander`: no Postgres DSN here; all 42 passed in `make test-pg`) | not timed |
| `pytest -q --junitxml` (counts) | 0 | 278 tests, 0 failures, 0 errors, 0 skipped | 17 s |

Logs are trimmed to the last 300 lines plus every FAIL, SKIP or panic line.

Not run: behaviour with a real model (no inference test is part of this review); `sf-rehearsal` stack not started.

## Spec trace (docs/specs/256-agent-tools.md)

`T` is `agents/tests/test_workspace_tools.py`.

| Scenario | Then (short) | Test | Result |
|---|---|---|---|
| S256-1 | path and line; only regular text files | `test_search_reports_file_and_line` (T:45) | pass |
| S256-2 | no forbidden or outside content; direct paths refused | `test_search_never_leaks_forbidden_or_outside_content` (T:62) | pass |
| S256-3 | bounded output with a note | `test_search_output_and_work_are_bounded` (T:82) | pass |
| S256-4 | requested lines, continue note, refusals | `test_read_file_ranges` (T:112), `test_read_file_cuts_large_files_and_says_how_to_continue` (T:131) | pass |
| S256-5 | only that text changes; CRLF and mode kept | `test_edit_file_replaces_one_exact_occurrence` (T:151) | pass for single calls; **fails for concurrent calls** (finding) |
| S256-6 | failed edit changes nothing | `test_edit_file_failure_changes_nothing` (T:174), `test_edit_file_refuses_forbidden_and_escaping_paths` (T:181) | pass |
| S256-7 | long file not rewritten whole | `test_write_file_refuses_to_rewrite_a_large_file` (T:192) | pass |
| S256-8 | bounded, labelled guidance | `test_agent_prompt_carries_bounded_repository_guidance` (T:211), `test_guidance_for_this_repository_is_small` (T:228), `test_unusable_guidance_adds_nothing` (T:236) | pass |
| S256-9 | tool lists per mode | `test_tool_lists_per_mode` (T:249) | pass |
| S256-10 | AGENTS.md change is high | `TestAgentInstructionsAreHighRisk` (`internal/risk/rules/rules_test.go:221`) | pass |
| S256-11 | require-human through scorer and Cedar; else allow-land | `TestAgentInstructionEditIsNotAutoLanded` (`internal/risk/rules/gate_test.go:22`) | pass |

## CI on the reviewed SHA

`go`, `agents`, `images`, `egress`, `compose-demo`:
https://github.com/tmorais/software-factory/actions/runs/51318644208 ; `work-item`:
https://github.com/tmorais/software-factory/actions/runs/51319371952 . All success.

## Gates

| # | Gate | Result | Evidence |
|---|---|---|---|
| 1 | Base and link | pass | base `main`; closes only #256; project item has Pillar P03, ADR-0010, Step agent-tools, Spec `docs/specs/256-agent-tools.md` |
| 2 | CI | pass | all check runs above succeeded on the reviewed SHA |
| 3 | Scope | pass | 10 files, all for #256 and its security fix (risk rule) |
| 4 | Invariants | pass | file access stays in `kit/workspace.py`; charter, policies, kill switch, budget, workflow untouched; spec 231 test text changes follow a spec change |
| 5 | Decision hygiene | pass | no new dependency or technology; decision log untouched |
| 6 | Suites run by reviewer | pass | table above |
| 7 | Spec match | **fail** | S256-5 does not hold for concurrent calls, and no test or spec line covers them |
| 8 | Hygiene | pass | no secrets or binaries in the diff; commits cite pillar and ADR |

## Other notes (not blocking)

- Security review at this SHA: pass. Its two low findings do not block: Auto-Fix reading guidance from the agent
  branch is a documented limit and the change still needs a person with the rules scorer; the case-sensitive rule
  matters only for an agent run on a case-insensitive filesystem.
- Forbidden and escaping paths: `search`, `read_file` and `edit_file` resolve through `Workspace._resolve`; search
  does not follow links. `write_file` refusing long files leaves `edit_file` for them.
- The A3 order test uses the real rules scorer and the Cedar policies, with an allow-land control.
- Escalation: none. The new risk rule only tightens policy.
