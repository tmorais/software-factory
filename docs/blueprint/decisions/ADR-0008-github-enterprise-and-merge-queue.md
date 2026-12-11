# ADR-0008 — GitHub Enterprise as SCM; merge-queue strategy for a mixed repo topology

| Field | Value |
|---|---|
| Status | Proposed |
| Door | One-way for SCM; two-way for merge-queue implementation |
| Date | 2026-12-10 |
| Deciders | Dir. Code Infrastructure, Dir. Factory Platform, Security Engineering |
| Pillars affected | P07, P08, P05 |
| Revisit trigger | Native merge queue p90 > 30 min on a monorepo after traffic shaping; or submitqueue pilot shows ≥ 30% land-time gain |

## Context
- Repo topology is **mixed**: a few platform monorepos plus a long tail of service repos.
- Uber open-sourced `submitqueue` (Apache-2.0, Go, Bazel-built): a speculative merge queue that validates multiple changes in
  parallel against predicted future states of HEAD, isolates offending changes and retries the rest. Providers: fake, git, github.
  The README marks it under active development; no release tags are published.
- AWS CodeCommit returned to general availability in November 2025, but GitHub Enterprise offers the ecosystem (Apps,
  merge queue, code scanning, Actions as fallback) and is where most harnesses integrate first.

## Decision

> **Amended by ADR-0014 (2026-12-11), both profiles:** GitHub stays the SCM, but the first-run merge queue is the **factory's own serial queue** behind the `Lander` port (update branch → wait for required checks → merge). GitHub's native queue needs an org on Enterprise Cloud for private repos ([github/docs#46506](https://github.com/github/docs/issues/46506)) and, by that wording, is not available to personal-account repos (inferred; the docs do not say so explicitly), so it becomes an optional `Lander` adapter. This applies to both profiles until an org on Enterprise Cloud exists.

We will use **GitHub Enterprise** as the SCM. Merge queue by topology:

| Repo type | Queue | Main verification |
|---|---|---|
| Platform monorepos | GitHub merge queue in W0–W1; **submitqueue pilot** on one monorepo in W2; adopt if it beats native by ≥ 30% land time | Bazel-batched full checks on main with bisect |
| Service repos (long tail) | GitHub merge queue | Per-repo full checks |

Agents act through a **GitHub App per agent × org** (scoped installation tokens, signed commits). Branch protection and
CODEOWNERS changes are forbidden to agents (P08-D06).

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| **GitHub Enterprise** | Ecosystem, Apps, merge queue, submitqueue provider exists | SaaS dependency (or GHES operations) | **Chosen** |
| GitLab self-managed on EKS | Full data control; merge trains | Heavy ops; fewer harness integrations | Ops cost |
| CodeCommit | AWS-native, back to GA | No native merge queue; thinner ecosystem | Ecosystem gap |

## Consequences
- **Positive:** Fastest integration path for harnesses, Buildkite, Argo CD and Backstage.
- **Negative:** submitqueue maturity risk; we may need to contribute upstream.
- **Risk:** GitHub API rate limits at agent volume → GitHub Apps with per-installation quotas, webhook-driven design, caching.

## Fitness function
Merge-queue wait p90 ≤ 30 min at peak; median PR land time ≤ baseline +10%.

## History
- 2026-12-11: Amended by ADR-0014 (local-first, AWS optional): scope note added under Decision.
