# ADR-0029 — Pinned open-source scanners for dependencies and insecure code

| Field | Value |
|---|---|
| Status | Accepted |
| Door | Two-way (pillar lead) |
| Date | 2026-12-23 |
| Deciders | Owner (adoption of the four tools and the workflow change, issue #255) |
| Pillars affected | P08, P06 |
| Revisit trigger | The job is red on `main` for more than 7 days, a finding escapes because of the count limit below, or CI moves to Buildkite (ADR-0011) |

## Context
A reviewing model cannot reliably know which dependency versions have published vulnerabilities, and its results vary
between runs. P06 lists fast static analysis among the checks and P08 owns supply-chain risk, but nothing ran. The
repository and its CI logs are public. The factory's CI container has no network (`make verify`).

## Decision
We will run `govulncheck` 1.11.0, `gosec` 2.31.0, `pip-audit` 2.10.1 and `bandit` 1.9.4, plus the existing `npm audit`,
in one GitHub Actions job and in `make security`, printing only counts.

- Vulnerability scanners (`govulncheck`, `pip-audit`, `npm audit`) must report nothing.
- Static analyzers (`gosec`, `bandit`) must report exactly the counts per severity in `scripts/security/baseline.json`.
- Python tools install from a hash-locked requirements file; Go tools are pinned by version and verified against the Go checksum
  database; actions are pinned by commit SHA.

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| Fail on any finding | Simplest, strictest | Red until every existing finding is triaged, and the reports would be public | Kept for vulnerability scanners only |
| Baseline file of findings, or inline suppressions | Catches swaps | Publishes where the unreviewed findings are, and reads as accepting them | Repository is public |
| Rule or severity exclusions | Short | Silences whole classes, including new code | Hides new findings |
| Compare with a scan of the base commit | No committed number | Two scans, and a new advisory or tool change shifts both sides unseen | More moving parts than the counts |
| Code scanning upload (CodeQL, SARIF) | Private alerts | A different tool and write permission | Not approved; can be added later |

## Consequences
- **Positive:** published advisories and new insecure patterns are reported on every PR, the same way every run.
- **Negative / costs:** the counts are public. One finding fixed and another of the same severity added in one change
  passes. A newly published advisory turns unrelated PRs red. `gosec` skips test files, and `bandit` does not scan
  `agents/tests`.
- **Risks and mitigations:** a scanner that does not run is an error, not a pass. Lower the baseline with each fix;
  at zero the file is empty and the gate is exact. The job is not a required check; only the owner can make it one.

## Fitness function
The `security` job runs `make security ARGS=--self-test`, which fails unless every scanner reports a finding in a
planted sample, then `make security`. Target: green on `main`. Guardrail: the baseline never rises without an owner
decision (it loosens a guardrail), and never covers a vulnerability scanner (tested).
