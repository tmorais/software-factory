# Spec 72: Baseline of the subagent delivery flow

| Field | Value |
|---|---|
| Issue | #72 (sub-issue of #49) |
| Pillar / ADR | P11 (tenet 5) / ADR-0021, ADR-0022, ADR-0024 |
| Status | Approved |

## Problem
Cutover exit row 9 of `docs/specs/49-self-hosting.md` says the subagent flow must be measured before the factory
builds its own features, so a self-hosted run can be compared with it and "better" is not a guess. The data lives
in GitHub (merged PRs, review comments, commits, the project). Nobody has computed it. This spec adds a script that
turns a GitHub snapshot into per-PR metrics and aggregates, and a committed baseline.

## Scope
- **In:** `scripts/flow_baseline.py` (`--fetch` writes a snapshot, `--from` reads one, both render a report);
  fixture-based tests; the baseline `docs/baselines/subagent-flow-2026-12.{md,json}` over merged PRs #38 onward.
- **Out:** capturing token cost (reported as null, see Open questions); the project's In Progress timestamps (GitHub
  exposes no field history through `gh`); comparing against self-hosted runs (a later slice of #49).

## Contract
- `python3 scripts/flow_baseline.py --fetch [--since 38] [--repo owner/name] --snapshot-out FILE` runs `gh` and writes
  a normalized snapshot. `python3 scripts/flow_baseline.py --from FILE [--json-out FILE] [--md-out FILE]` reads one.
  Both can be combined (`--fetch` then report in the same run). Python 3 stdlib only.
- **Snapshot (normalized at fetch time):** `{schema, repo, fetched_at, since, prs[], epic}`. Each PR holds
  `number, title, created_at, merged_at, issues[{number, created_at, closed_at}], comments[{at, role, kind}],
  commit_times[], has_proof, spec_scenarios`. Logins and comment bodies are never stored; titles are scrubbed of
  emails and token shapes; `role` is `owner` for the
  repository owner and `agent` for anyone else; `kind` is `changes_requested`, `review` or `other`.
- **Per-PR metrics:** `wall_clock_hours` (PR created to merged), `issue_cycle_hours` (issue created to closed),
  `review_rounds` (comments starting `**Review: changes requested**`), `sent_back` (rounds > 0),
  `commits_after_first_review` (commits after the first comment starting `**Review`), `has_proof`, `spec_scenarios`,
  `cost_usd`.
- **Aggregates:** for each numeric metric, `n`, `median` and `p90` (nearest rank) over non-null values; send-back
  rate; proof coverage.
- **Null rule:** a metric that cannot be computed is `null` and the PR lists `nulls: {metric: reason}`.

## Scenarios

### S72-1: Per-PR metrics are computed from the snapshot
- **Given** a snapshot with a PR created at T0, merged at T0+3h, with two `**Review: changes requested**` comments,
  one commit before and two after the first review, a proof file and a spec of 4 scenarios
- **When** the report is built
- **Then** that PR has `wall_clock_hours` 3.0, `review_rounds` 2, `sent_back` true, `commits_after_first_review` 2,
  `has_proof` true and `spec_scenarios` 4
- **Test level:** unit

### S72-2: Output is deterministic for a fixed snapshot
- **Given** one snapshot, with its PR list shuffled in a second copy
- **When** the JSON and Markdown reports are rendered twice each
- **Then** all four are byte-identical to their counterparts and PRs are ordered by number; the report holds no
  wall-clock time of its own (it uses the snapshot's `fetched_at`)
- **Test level:** unit

### S72-3: A PR without a proof is flagged, not dropped
- **Given** a snapshot where one PR has no `docs/proofs/pr-<N>/PROOF.md`
- **When** the report is built
- **Then** the PR is still listed and in the aggregates, with `has_proof` false and a `no-proof` flag; the summary
  counts it under `prs_without_proof`
- **Test level:** unit

### S72-4: Unavailable metrics are null with a reason, never guessed
- **Given** PRs with no review comment, no spec file and no closing issue date
- **When** the report is built
- **Then** `cost_usd` is null for every PR with the reason that token cost is not recorded in GitHub data;
  `commits_after_first_review` is null (reason: no review comment); `spec_scenarios` is null (reason: no spec in the
  PR, or a spec without `### S<issue>-<n>` headings, never a guessed 0); `issue_cycle_hours` is null (reason: issue not closed or none linked); null values are excluded from medians and
  p90 and `n` shows how many were used
- **Test level:** unit

### S72-5: No secrets or personal data in the output
- **Given** a raw `gh` payload with author logins, an email and a token-shaped string in a PR title and comment bodies
- **When** it is normalized and rendered
- **Then** neither the snapshot nor the reports contain any login, email or token, comment bodies are absent, authors
  appear only as `owner` or `agent`, and the sanitizer `--check` passes on the output directory
- **Test level:** unit

### S72-6: Aggregates are medians and p90 over non-null values
- **Given** wall-clock values 1, 2, 3, 4, 10 hours (and one null)
- **When** the aggregates are built
- **Then** `n` is 5, `median` is 3 and `p90` is 10 (nearest rank); with no values, `median` and `p90` are null
- **Test level:** unit

### S72-7: Review rounds and send-back count only changes-requested comments
- **Given** a PR with one `**Review: changes requested**` comment, a `**Reviewed and merged**` comment and a
  `**Proof of work**` comment
- **When** the report is built
- **Then** `review_rounds` is 1 and `sent_back` is true; a PR with only `**Reviewed and merged**` has 0 rounds and is
  not sent back; the send-back rate is the share of PRs sent back
- **Test level:** unit

### S72-8: Fetch mode builds the snapshot through `gh` and nothing else
- **Given** a fake `gh` runner returning canned JSON for `pr list`, `pr view`, `issue view` and the spec contents
- **When** `--fetch` logic runs
- **Then** only `gh` commands are issued, merged PRs below `--since` are skipped, scenario headings
  (`### S<n>-<k>`) in the PR's spec file are counted, and the snapshot validates; the tests never touch the network
- **Test level:** unit

## Non-functional
- Stdlib only; no network in tests; no model calls. Output carries no secrets, logins or comment bodies (ADR-0015
  rule 3, P08); `scripts/sanitize_proof.py --check docs/baselines` must pass.
- A `gh` failure aborts `--fetch` with a non-zero exit and writes nothing.

## Open questions
None blocking. Recommendation for later (not part of this change): capture token cost where it is produced, in the
agent runtime's usage telemetry (`agents/factory_agents/kit` budget and the `factory.*` OTel metrics), and have the
coordinating session record spend per subagent run on the PR as a `**Cost:** <usd> <tokens>` comment; the script can
then read it without guessing.
