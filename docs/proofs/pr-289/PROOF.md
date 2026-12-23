# Proof of work: PR #289

- PR: https://github.com/tmorais/software-factory/pull/289. Issue: #288.
- Reviewed head: `b00e40a414fab01ea9fe9752995e774df19c3f68`. Merge base: `28587172a07831b9aa56d34adffcfff2d247abeb`.
- Date (UTC): 2026-12-23.
- go version go1.27.5 darwin/arm64. Python 3.15.3. Docker version 29.10.2, build 57d3ebd.
- Route: ordinary. 17 local Work Orders were read, all target tmorais/factory-sandbox.
- Memory check (P13): the nightly brief was outdated, so `docs/diary/lessons.md` was used. Lesson applied: record each suite exit separately.

## Commands
Logs are trimmed to the last 300 lines plus every FAIL, SKIP or panic line. All ran in a detached worktree at the reviewed head.

| Command | Exit | Counts | Duration |
|---|---|---|---|
| `make setup-agents` | 0 | | 8s |
| `make lint` | 0 | | 3s |
| `make test` | 0 | Go 912 pass, 0 fail, 42 skip. Python 288 pass, 0 fail, 0 skip | 49s |
| `make test-e2e` | 0 | 7 pass, 0 fail, 0 skip | 14s |
| `make test-pg` (own throwaway Postgres `rv-pg-289`, removed after) | 0 | 112 pass, 0 fail, 0 skip | 2s |

The 42 Go tests skipped in the unit run have no database there. Every one of them passed in `make test-pg`.
Go and Python counts come from separate `-json` and `--junitxml` runs at the same head.

## Spec trace
exempt: docs only (stated in issue #288, the PR body and the project Spec field).

| Behaviour verified | How | Result |
|---|---|---|
| Only `README.md` changes; `git diff --check` | full diff read | pass |
| C4 level 1, 2 and 3 diagrams replace the outdated ones | diff read | pass |
| Level 2 matches the Compose file, egress entrypoint and console | read at head | pass |
| Level 3 drawn edges match Go and Python imports and calls | `go list`, source read | pass |
| All 8 Mermaid blocks render, `default` and `dark` themes | mermaid-cli 12.2.0, 16 of 16; level diagrams viewed | pass |
| 79 relative links and anchors resolve | script | pass |
| README says 27 ADRs | 27 ADR files | pass |

The component diagrams are simplified, as the PR body says: some real edges are not drawn (for example Factory API to kill switch).
Rendering on GitHub itself and a running Compose stack were not checked here.

## CI on the reviewed head
| Check | Result | Run |
|---|---|---|
| agent-image | pass | https://github.com/tmorais/software-factory/actions/runs/51352176995/job/158650368230 |
| agents | pass | https://github.com/tmorais/software-factory/actions/runs/51352176995/job/158650368301 |
| compose-demo | pass | https://github.com/tmorais/software-factory/actions/runs/51352176995/job/158650367802 |
| egress | pass | https://github.com/tmorais/software-factory/actions/runs/51352176995/job/158650368087 |
| go | pass | https://github.com/tmorais/software-factory/actions/runs/51352176995/job/158650368538 |
| images | pass | https://github.com/tmorais/software-factory/actions/runs/51352176995/job/158650368714 |
| work-item | pass | https://github.com/tmorais/software-factory/actions/runs/51352184076/job/158650394917 |

## Gates
| Gate | Result | Evidence |
|---|---|---|
| 1 Base and link | pass | base main; closes only #288; project Pillar, ADR, Step set; Spec exempt in body and project |
| 2 CI | pass | all checks above on the reviewed head |
| 3 Scope | pass | README only, matches the issue |
| 4 Invariants | pass | no code, contract, policy or workflow change |
| 5 Decision hygiene | pass | no new technology or reversed decision; decision log untouched |
| 6 Suite | pass | commands above |
| 7 Spec match | pass | docs-only exemption |
| 8 Hygiene | pass | no secrets or binaries; authored commits cite ADR-0014 (the merge-from-main commit has no ID) |
| 9 Security | pass | dispatch `ctx_9b2deb9214ec` (claude-sonnet-5-6), verdict pass for this head, findings 0 critical, 0 high, 0 medium, 0 low |

Gate 9 detail: the worker loaded its whole definition from `origin/main`, read the whole diff, ran on its own terminal in a
separate main checkout whose HEAD and reflog never held the reviewed head. Clean checkout: not verifiable.
An earlier pass on the same head (`ctx_7e951649e8c8`) was not relied on, because its transcript shows the definition cut to
20 lines. An earlier pass on `e0fae935` (`ctx_70e0a5e8403d`) covers a previous head. No review of this PR returned block.

A temporary-directory path in `unit.log` that the sanitizer left (`/private` prefix) was replaced with `$TMPDIR` by hand.
