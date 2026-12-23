# ADR-0027 — A separate security reviewer gates every change

| Field | Value |
|---|---|
| Status | Accepted |
| Door | Two-way (pillar lead); removing or weakening the gate loosens policy and needs the owner |
| Date | 2026-12-23 |
| Deciders | Owner (requirement stated in the coordinator session on 2026-12-23), Platform |
| Pillars affected | P08 |
| Revisit trigger | A vulnerability the reviewer should have found is found in merged code, or the fitness function fails once |

## Context
- The pre-push check catches secrets and forbidden paths, and the `pr-reviewer` (ADR-0022) checks that no credentials
  are in the diff. Nobody reviews a change for vulnerabilities (#253).
- The owner made a mandatory OWASP security check for every change non-negotiable, whether the change goes through the
  factory or is built by hand through chat.
- Agents post through the owner's GitHub account, so a PR comment does not show who reviewed.

## Decision
We will require, as a ninth merge gate, a pass on the exact reviewed head from a separate read-only
`security-reviewer` agent (`.claude/agents/security-reviewer.md`) before any pull request merges or any factory order
is approved.

- **Standards:** OWASP Top 10:2025, OWASP Top 10 for LLM Applications 2026, OWASP Top 10 for Agentic Applications
  2026, ASVS 5.0.0.
- **Independence:** a fresh Orca worker per PR head, started from a clean checkout of `main`. It is neither the author
  nor the `pr-reviewer`. The `pr-reviewer` never does or waives this review.
- **Evidence:** the coordinator passes the worker's dispatch reference and private report path. The `pr-reviewer`
  checks Orca's worker record and transcript and the report header against the head (gate 9).
- **Code:** `security` is one of `GATES` in `scripts/factory_review.py`, so a factory approval without it is held.
- **Scope:** no change type is exempt. A later head needs a new review unless only `docs/proofs/pr-<N>/` changed.
- **Findings:** critical, high and medium block. Only the owner accepts a blocking finding.
- **Disclosure:** the repository is public; a vulnerability already on `main` stays in the private report.

This amends ADR-0022: one more gate, and accepting a blocking finding joins its escalations.

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| Separate security agent as a merge gate (chosen) | Own context and checklist; covers chat-built and factory-built changes; no new technology | One more model run per head; same model family as the author | n/a |
| Add a security item to `pr-reviewer` | No extra run | Competes with eight other gates in one context; the reviewer judges its own security pass | No independence |
| Claude Code's built-in `/security-review` | Nothing to maintain | Not pinned to the OWASP lists, no verdict bound to a head, no public-repository rule | Cannot serve as a gate |
| Deterministic scanners only | Repeatable, cheap to run | Needs a tool decision (#255); misses design and agent-behaviour flaws | Complements, does not replace |
| Step inside the factory workflow only | Enforced by code | Misses changes built by hand; workflow change (#254) | Later, in #254 |

## Consequences
- **Positive:** every change gets a written, head-bound security verdict; findings are traceable to a category.
- **Negative / costs:** one Sonnet run per PR head, and again after every non-proof push or branch update. The six
  seeded trials in #253 give the order of magnitude for small diffs (see the PR); a real PR costs more.
- **Limits:**
  - A model can miss vulnerabilities and results vary between runs. A pass is evidence, not proof of safety.
  - It is not a scanner: no dependency, CVE or static analysis guarantees (#255).
  - "Read-only" is an instruction; the agent has a shell.
  - Verification of the pass is procedural. Code enforces only that `security` is true in `check_review`, which covers
    `tmorais/software-factory`. For other repositories the coordinator's pass before approval is a rule until the
    factory has its own step (#254).
  - Same model family as the implementer, so blind spots correlate.
- **Risks and mitigations:** prompt injection through the diff, mitigated by treating it as data and reporting steering
  attempts, and by running outside the candidate checkout. Public disclosure of an existing flaw, mitigated by the
  private report section.

## Fitness function
Every PR merged after this ADR records a gate 9 pass with a dispatch reference for the merged head (or a proof-only
descendant) in its `PROOF.md`: 100%, guardrail zero merges without one. Whenever the agent file changes, seeded diffs
(planted vulnerabilities, an injected instruction, a clean change) are rerun: every planted flaw is reported and the
clean diff passes.

## Kill criterion (if Experimental)
Not experimental.

## History
- 2026-12-23: accepted; amends ADR-0022 (#253).
