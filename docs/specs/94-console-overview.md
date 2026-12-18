# Spec 94: Operational overview

| Field | Value |
|---|---|
| Issue | [#94](https://github.com/tmorais/software-factory/issues/94) |
| Pillar / ADR | P10 / ADR-0015, ADR-0023, ADR-0024; builds on spec 41 (Console v1), spec 92 (live refresh) and `GET /v1/stats` (spec 50) |
| Status | Approved |

## Problem
Operators of the console can list Work Orders but cannot see throughput at a glance: how many orders moved in the last
day, how many that finished landed, how often Auto-Fix was needed, how long runs take and what the agent step cost.
`GET /v1/stats` already computes these figures. Several of them are sampled or unavailable, and a dashboard that shows
a missing figure as `0` or `$0.00` would mislead (ADR-0015: the read model never invents data).

## Scope
- **In:** a read-only `#/overview` view in the console that reads `GET /v1/stats?window=24h`: Work Orders updated in the
  window (total, by status, by work class), terminal land rate, Auto-Fix incidence, p50/p90 duration and sampled agent
  spend with its exclusions. It refreshes on the `/v1/events` signal and by polling, like the other views (spec 92).
  A nav link, responsive layout, keyboard and screen-reader support.
- **Out:** a window selector, time series, token or total cost, recovery rate, server changes (none are needed), write
  actions, new dependencies.

## Contract
- Route `#/overview` renders `<sf-overview>`. The client calls `GET /v1/stats?window=24h` (same origin, GET only).
- Response fields read: `window`, `since`, `until`, `total`, `truncated`, `by_status`, `by_work_class`, `terminal`,
  `land_rate`, `auto_fix_rate` (`{value, sample, reason?}`), `duration_seconds` (`{p50, p90, sample, reason?}`) and
  `spend` (`{agent_usd, sample, reason?}`). A `value` of `null` means *unknown*; `0` means *measured zero*.
- A response that is not an object with a numeric `total` is a malformed response and shows the error state.
- Counts cover Work Orders whose last update falls in the window, by their current status. They are not "created in".
- Spend is the recorded agent step only, summed over the sampled terminal Work Orders (the server reads at most the
  newest 100). It excludes Auto-Fix attempts and unsampled orders, so the view labels it a lower bound and never
  calls it total cost.

## Scenarios

### S94-1: Sample
- **Given** one landed Work Order and one pending Work Order in the window
- **When** the overview loads
- **Then** the page shows a total of 2, a land rate of 100% over a sample of 1 terminal Work Order, and the by-status
  table lists both statuses.
- **Test level** — view (node:test)

### S94-2: Partial data
- **Given** an empty window, an unavailable audit sink, or a truncated scan
- **When** the overview renders
- **Then** an unknown figure reads "Unavailable" with the server's reason, a measured zero reads `0` or `0%` with its
  sample size, and truncation shows a visible notice that the figures cover only the newest Work Orders. No unknown
  figure is shown as zero.
- **Test level** — view (node:test)

### S94-3: Spend
- **Given** terminal Work Orders, some of which used Auto-Fix
- **When** agent spend is displayed
- **Then** the label says agent spend over a sample, states that Auto-Fix attempts and unsampled orders are excluded,
  and never says total cost. A null spend is "Unavailable", never `$0.00`.
- **Test level** — view (node:test)

### S94-4: Durations
- **Given** terminal Work Orders with p50 and p90 durations in seconds, or none
- **When** the overview renders
- **Then** durations read in human units (`45s`, `12m 5s`, `2h 3m`, `1d 2h`) with the sample size, or "Unavailable".
- **Test level** — view (node:test)

### S94-5: Error and safety
- **Given** the stats request fails or the body is malformed, or API strings contain markup
- **When** the overview renders
- **Then** the error state shows the message and a Retry button, and hostile strings stay text nodes.
- **Test level** — api and view (node:test)

### S94-6: Route and navigation
- **Given** the hash `#/overview`
- **When** the router parses it
- **Then** it resolves to the overview route and round-trips through `linkTo`; the nav has an Overview link.
- **Test level** — router and static (node:test)

### S94-7: Live refresh
- **Given** the overview is open and a status event arrives, or the poll interval elapses
- **When** the refetch succeeds
- **Then** only the live region is replaced (focus is kept) and the "As of" time moves; if the refetch fails the old
  figures stay and the existing sync strip reports it.
- **Test level** — view (node:test) for the live region; the shared reconciler is covered by spec 92 tests

## Non-functional
- Read-only. No prompts, credentials or tool arguments are shown: `/v1/stats` carries only aggregates.
- Accessible: one `h1`, labelled sections, tables with captions and `scope`, status never conveyed by colour alone,
  visible focus, works at 320px width, honours the dark colour scheme.
- No new dependencies (ADR-0023 fitness function).
