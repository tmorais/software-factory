# ADR-0021 — Every work item is tracked on the Software Factory GitHub Project

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way (pillar lead) |
| Date | 2026-12-13 |
| Deciders | Platform (local profile) |
| Pillars affected | P09 (governance), P14 (adoption & change) |
| Revisit trigger | The `work-item` check is bypassed or worked around more than once a month, or work moves to a tracker other than GitHub Projects |

## Context
- Work is delivered as PRs to `main` by humans and agents. Nothing shows at a glance what is in progress, in review or done, or which pillar and ADR a change serves.
- AGENTS.md asks for pillar/ADR IDs in commits and PRs, but nothing enforces it and it is not visible outside the PR.
- The GitHub Project "Software Factory" (https://github.com/users/tmorais/projects/2) is linked to the repo and has fields Status (Todo / In Progress / In Review / Done), Pillar (P01-P15, Platform), ADR and Step.

## Decision
We will track every work item as an issue on the Software Factory project, with Pillar, ADR and Step set. Each PR closes exactly one such issue (`Closes #N`). A separate workflow, `work-item` (`.github/workflows/work-item.yml`), fails any PR whose `closingIssuesReferences` contain no issue of this repo. There is no escape hatch (no `no-issue` label).
- Status moves to In Progress when work starts and to In Review when the PR opens. Merge moves it to Done.
- A follow-up found mid-work gets its own issue.
- Claude Code practice: each work item is delegated to a subagent running Sonnet 5.6 (`model: "claude-sonnet-5-6"`) in an isolated worktree when it is self-contained. The coordinating session plans, verifies the PR and never merges. Rules live in AGENTS.md (Work tracking) and CLAUDE.md.

## Options considered
| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| Issue per PR, enforced by CI (chosen) | Visible board, auditable link from change to intent, cheap | One extra step per change | n/a |
| Convention only | No tooling | Drifts silently | Not enforced |
| `no-issue` label as escape hatch | Fits trivial fixes | Becomes the default path | Defeats the purpose; trivial work still gets a small issue |
| PR-only tracking (project holds PRs) | No issues | No place to plan before a PR exists | Work must be visible before it starts |

## Consequences
- **Positive:** one board shows what is being worked on; every PR traces to a pillar and ADR.
- **Negative / costs:** an issue is needed even for small changes. The check makes one GraphQL call (with up to three tries, because `closingIssuesReferences` can lag after an edit).
- **Risks / follow-ups:**
  - Issues #21-#35 were backfilled as Done for past work.
  - The project's built-in workflows (item added, closed, merged) are enabled in the GitHub UI, not in this repo.
  - Branch protection is done: ruleset `protect-main` requires a PR (squash only, 0 approvals) and the checks work-item, go, agents, compose-demo, egress and images.
  - Pillar, ADR and Step on the issue are set by hand; the check does not verify them.

## Fitness function
The `work-item` CI job passes on every merged PR, and is a required status check on `main`. Guardrail: zero merged PRs without a closing issue in this repo.

## Kill criterion (if Experimental)
n/a (Proposed).

## History
- 2026-12-13: proposed.
- 2026-12-13: the wording "the coordinating session ... never merges" is amended by ADR-0022: a reviewer agent merges every PR; the coordinating session still does not merge.
- 2026-12-23: the implementer model is pinned to Sonnet 5.6 (#315), previously the `sonnet` alias.
