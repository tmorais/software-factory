# ADR-0004 — Delivery capacity is a precondition for each autonomy step

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way (thresholds), one-way (the principle) |
| Date | 2026-12-10 |
| Deciders | VP Engineering, Dir. Code Infrastructure, Dir. Factory Platform |
| Pillars affected | P07, P11, P15 |
| Revisit trigger | Merge queue p90 wait > 30 min for 2 consecutive weeks; or median land time +25% vs. baseline |

## Context
Uber reports that at agent speed the merge queue wait rose from ~10 minutes to ~3.5 hours at Monday peak, CI ran 2× the
jobs of a year earlier, the median PR took twice as long to land, and branches piled up in source control. Their lesson:
queues built for human pace jam at agent pace; shape traffic at peak before rebuilding the queue. They state cycle time
is not yet solved.

## Decision
We will gate every autonomy promotion (P15 level change, new green-lane enrollment, new scheduled loop) on a **capacity
check**: modeled added load must keep merge-queue p90 wait, CI queue p90 and median PR land time within thresholds.

| Capacity SLO | Threshold (initial) |
|---|---|
| Merge queue wait p90 | ≤ 30 min (peak hour) |
| CI queue wait p90 | ≤ 10 min |
| Median PR land time | ≤ baseline +10% |
| Stale branch count per repo | ≤ 2× baseline |

Traffic-shaping rules apply from day one: very large PRs defer off-peak; quick checks on PRs, full checks batched on main;
deploy only from verified main; agent-originated PRs carry a priority class below human hotfixes.

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| A. Scale infra reactively | No upfront spend | Uber's experience shows the lag hurts flow for quarters | Too slow |
| **B. Capacity gate per autonomy step** | Ties spend to value; protects cycle time | Slows promotions when infra lags | **Chosen** |
| C. Overprovision now | Simple | Waste if adoption lags | Poor capital efficiency |

## Consequences
- **Positive:** Throughput gains do not convert into queue time.
- **Negative:** Code Infrastructure becomes a critical path for the autonomy roadmap; needs dedicated funding.

## Fitness function
Median PR land time and lead time for changes do not worsen while agentic PR share grows.
