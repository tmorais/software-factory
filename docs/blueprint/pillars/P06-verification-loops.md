# P06 — Verification Loops

| Field | Value |
|---|---|
| Accountable | Director, Code Validation & CI |
| Responsible | Code Validation, CI, Factory Platform, Developer Experience |
| Consulted | Security Engineering, Quality Engineering |
| Status | Proposed |
| Version | 0.2 |
| Last reviewed | 2026-12-10 |
| Next review | 2027-03-10 |
| Related | P07, P08, P13, ADR-0003 |

## 1. What this pillar decides
Which check runs in which loop, who (machine or human) decides at each loop, how CI heals itself, and how AI Review is
built and calibrated. Landing and merge are in P07.

## 2. Signals from the sources
- **Uber — "run each check in the fastest loop that can answer it":**
  1. **Inner loop (pre-push):** `aifx validate --fix` (lint, tests, rules, auto-fix) across Go, Web, Java, Android, iOS, Python
     and per-team commands; mutation testing in progress; TLA+ and Lean explored. Result: ~20% fewer CI runs per PR, CI failure
     rate 35% → 25%. Heavy checks stay later.
  2. **PR loop (self-healing CI):** Auto-Fix classifies failures and picks a runbook; infra failures get no agent; a second agent
     verifies each fix; a fix counts only when CI is green; never delete tests or overwrite commits. ~4K Auto-Fix PRs/month,
     −39% time-to-green.
  3. **Review loop (AI Review):** severity (high/medium/low), source (General Review, AI Linter, Team Skill), link to run page;
     three saved stages (General, Global Skills, Team Skills from 100+ teams); read-only tools; 8-minute budget; changed lines
     only, deduped, ranked. ~70% of comments addressed; ~10× more comments. Lesson: wrong confidence scores destroy trust.
- **AI-DLC:** Sensors are deterministic checks bound to stages, firing on write or at the gate, `advisory` or `blocking`;
  six ship (linter, type-check, required-sections, traceability, upstream-coverage, claim-sources). Reviewer agents run per
  stage; architecture reviewer agent. Construction verification command is receipt-bound and approved by a human.

## 3. Drivers and constraints
- **Constraint:** The fixer never weakens tests (tenet 8), enforced by policy (P08).
- **Driver:** Time-to-green; CI cost per PR; reviewer attention per PR.
- **Driver:** Trust — every AI finding links to its trace.

## 4. Decisions

| ID | Decision | Status | Door | Confidence | Revisit when |
|---|---|---|---|---|---|
| P06-D01 | Loop placement policy (table below) is normative; moving a check later needs a waiver | Proposed | Two-way | High | — |
| P06-D02 | One CLI `factory validate --fix` wraps per-language checks and AI-DLC sensors; same image as CI | Proposed | Two-way | High | — |
| P06-D03 | Self-healing CI: classifier → runbook → fixer agent → independent verifier agent; infra failures routed to humans | Proposed | Two-way | Medium | H7 killed |
| P06-D04 | AI Review harness: read-only, fixed time budget, 3 saved stages, changed-lines filter, severity calibrated on labeled history | Proposed | Two-way | Medium | Addressed-rate < 50% for 4 weeks |
| P06-D05 | No numeric confidence scores shown to engineers until calibrated (Brier score target met) | Proposed | Two-way | High | Calibration target met |
| P06-D06 | Mutation testing on changed code for chartered lights-out classes | Experimental | Two-way | Low | Cost per PR > threshold with no escaped-defect benefit |

### P06-D01 — Loop placement

| Check | Inner (pre-push) | PR loop | Review loop | Merge loop (main, batched) |
|---|---|---|---|---|
| Format, lint, type-check | ✔ blocking (auto-fix) | re-run | — | — |
| Unit tests on affected targets | ✔ blocking | re-run | — | — |
| AI-DLC sensors (traceability, required sections) | ✔ (write-time) | gate-time | — | — |
| Secrets scan, SAST (fast rules) | ✔ | ✔ full | — | — |
| Integration tests, contract tests | — | ✔ | — | ✔ |
| AI Review (general, global, team skills) | optional local | — | ✔ | — |
| Full build, full suites, library builds | — | — | — | ✔ batched |
| Mutation testing (chartered classes) | — | ✔ changed code | — | — |
| DAST / pentest (AWS Security Agent) | — | — | — | scheduled + pre-release |

### P06-D03 — Self-healing CI rules
1. Classify: code vs. test vs. flaky vs. infra. Infra → page owning team; no agent.
2. Select runbook (e.g., coverage: rule out build errors, add targeted tests, never reshape code to be testable, re-run).
3. Fixer pushes a commit to the same PR; verifier agent (different model or prompt family) checks intent preservation.
4. Policy blocks: test deletion, assertion relaxation, skip annotations, force-push, edits outside PR paths.
5. Success = CI green on the fixed commit. Two failed attempts → hand to human with trace.

## 5. Reference implementation on AWS
- **Inner loop:** devpod image with `factory validate`; same container image in Buildkite.
- **PR loop:** Buildkite agents on EKS with priority queues and Bazel remote cache/execution for monorepos (ADR-0011); Temporal orchestrates Auto-Fix (ADR-0007); fixer and verifier are Strands agents on AgentCore Runtime (ADR-0010).
- **Review loop:** Strands review agent on AgentCore Runtime with a read-only tool allow-list `[read, grep, zoekt_search, load_skill, submit_findings]`, 8-minute timeout, and a code server MCP fetching changed files; findings posted through its GitHub App.
- **Security:** AWS Security Agent for design/code review and on-demand pentest on release candidates.

## 6. Fitness functions

| Function | Target | Guardrail | Source |
|---|---|---|---|
| CI runs per PR | −20% | Escaped defects flat | CI analytics |
| CI failure rate | ≤ 25% | — | CI analytics |
| Time-to-green (Auto-Fix PRs) | −30% | Tests deleted/relaxed = 0 | CI + policy logs |
| AI Review comments addressed | ≥ 65% | Review-to-close time not worse | SCM |
| Standard checks skipped | ≤ 1.5% | Not +5% relative | CI |

## 7. Open questions
1. Do we build the review harness or buy (AWS Security Agent, vendor tools) for general review?
2. Which labeled history do we use to calibrate severity, and who labels?
3. What CI cost per PR is acceptable for mutation testing?

## 8. Sequencing and ownership

| Wave | Deliverable | A | R | Exit criterion |
|---|---|---|---|---|
| W0 | `factory validate --fix` for top 3 stacks; baseline CI metrics | Dir. CV/CI | CV | CI failure rate measured per repo |
| W1 | AI Review v1 (general + global skills); Auto-Fix in babysitting mode | Dir. CV/CI | CV, FP | Addressed rate ≥ 50% |
| W2 | Team skills in review; managed self-healing CI on enrolled repos | Dir. CV/CI | CV, FP | −30% time-to-green |
| W3 | Mutation testing for chartered classes; calibrated severity | Dir. CV/CI | CV | Brier target met |

## 9. Changelog

| Version | Date | Change | Decision IDs |
|---|---|---|---|
| 0.1 | 2026-12-10 | Initial baseline | D01–D06 |
| 0.2 | 2026-12-10 | Platform build stack integrated (ADR-0006 to ADR-0012) | Reference implementation: Buildkite, Temporal, Strands |
