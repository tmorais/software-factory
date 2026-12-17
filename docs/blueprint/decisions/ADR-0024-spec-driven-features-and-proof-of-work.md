# ADR-0024 — Spec-driven features, reviewer-run tests and a committed proof of work

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way (pillar lead) |
| Date | 2026-12-13 |
| Deciders | Owner (decisions of 2026-12-13 on issue #48), Platform (local profile) |
| Pillars affected | P06 (verification loops), P09 (governance), P11 (audit and evidence) |
| Revisit trigger | A merged feature has no spec trace, a proof is committed with a secret in it, or the proof directory grows enough to slow clones |

## Context
- ADR-0022 lets a reviewer agent merge every PR. Its gates trusted the implementer's test plan and CI. Nothing tied a feature to a written statement of what it must do, and the owner had no way to audit what the reviewer ran.
- The owner decided on 2026-12-13 (issue #48): every PR links a spec; the reviewer produces a proof of work for each PR it approves; and, superseding the first idea of a gist, proofs are committed to the repo after sanitizing, with raw logs kept local.
- Logs carry tokens, credentialed DSNs, home paths, emails and hostnames. A proof in the repo is visible to everyone with read access, so sanitizing is a hard gate.
- ADR-0021 (work items on the project) and ADR-0022 (reviewer agent) are the base. The PR template, `AGENTS.md` and the reviewer definition carry the rules.

## Decision
We will write a spec with scenario IDs for every feature, have the reviewer run the whole test suite itself and keep `main` green, and have the reviewer commit a sanitized proof of work to every PR it reviews.

- **Specs.** A feature or behaviour change has `docs/specs/<issue>-<slug>.md`, from `docs/specs/_template.md`, before or with the code. Scenarios are `S<issue>-<n>`, stable, with Given/When/Then. Each has at least one test tagged `// spec: S<issue>-<n>` or `# spec: S<issue>-<n>`. A spec with open questions blocks implementation until the owner answers. Pure refactors, docs-only changes and dependency bumps are exempt; the issue says which. The PR body has a `Spec:` line and the project's **Spec** field holds the link.
- **Reviewer runs the suite.** For every PR the reviewer runs `make lint`, `make test`, `make test-e2e` and `make test-pg` itself at the reviewed SHA, and confirms CI's `compose-demo`. It builds a scenario → test → result table. A partial run is blocked, never merged.
- **Main stays green.** After each merge the reviewer watches CI on the merge commit. If it is red, it opens an issue and no other PR merges until `main` is green.
- **Proof of work.** The reviewer writes `docs/proofs/pr-<N>/PROOF.md` and trimmed logs, runs `scripts/sanitize_proof.py` on them, commits only that directory to the PR branch, and sets the project's **Proof** field to the file on `main` after the merge. If the proof cannot be sanitized it is not committed and the PR is blocked. Implementers never edit `docs/proofs/`. Full raw logs stay in the gitignored `.proofs/` on the reviewer's machine and are never uploaded.

## Options considered
| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| Secret gists | Easy to link | Blocked as a data-leakage risk; lives outside the repo | Rejected by policy and by the owner's decision |
| CI artifacts | No repo growth | Expire after 90 days; produced by CI, not by the reviewer's own run | Does not show what the reviewer ran, and does not last |
| Local only (`.proofs/`) | Nothing leaks | The owner cannot see it without access to the reviewer's machine | No owner visibility |
| Committed, sanitized proof (chosen) | Durable, versioned, reviewable with the PR, linked from the project | Repo grows; sanitizing must be reliable | n/a |

## Consequences
- **Positive:** every feature has a stated contract and a trace to its tests; the owner can audit any merge from one file; `main` breakage is caught by an independent run.
- **Negative / costs:** each PR adds a proof commit and a longer reviewer run (lint, unit, e2e, Postgres). Writing a spec adds work before coding.
- **Risks and mitigations:**
  - A secret slips into a committed proof. Mitigation: the sanitizer redacts by rule and then runs an independent residue scan; the reviewer blocks on any residue; CI re-checks `docs/proofs` on every push.
  - The sanitizer misses a new secret shape. Mitigation: add the rule and a test with a spec scenario; see the revisit trigger.
  - The reviewer's write to the PR branch could be abused. Mitigation: it adds only `docs/proofs/pr-<N>/`, verified with `git diff --name-only`, and gate 1 fails any other proof edit.

## Fitness function
Every merged feature PR has `docs/proofs/pr-<N>/PROOF.md` with a complete spec trace, and `python3 scripts/sanitize_proof.py --check docs/proofs` passes. The check runs in CI as a step of the existing `agents` job, not as a new required check. Guardrail: zero features merged without a spec or a stated exemption.

## Kill criterion (if Experimental)
n/a (Proposed).

## History
- 2026-12-13: proposed. Extends ADR-0022 with spec, test and proof gates.
- 2026-12-13: proof commit is gated by one chain, sanitize then `--check` then verify grep; `make test-pg` logs host:port only, never the DSN (#59, spec 59).
