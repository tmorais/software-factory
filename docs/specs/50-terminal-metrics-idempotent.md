# Spec 50: terminal Work Order metrics are recorded once

| Field | Value |
|---|---|
| Issue | #50 |
| Pillar / ADR | P10 / ADR-0019 |
| Status | Approved |

## Problem
`Activities.UpdateStatus` calls `OnTerminal` (the Work Order duration histogram) whenever the new status is
terminal. A Temporal activity retry re-runs the activity with the same input, so one Work Order can record
its duration twice and skew the histogram.

## Behaviour
`OnTerminal` fires only on a real transition into a terminal status: the stored status before the update is
not terminal and the new one is. A repeat of the same terminal update (a retry) records nothing. If the
previous record cannot be read, the observation is skipped and `SetStatus` still runs and reports its error.
The `OnStatus` counter is out of scope.

## Scenarios
- **S50-1** First terminal transition: a Work Order moves from `running` to `landed`; the duration is observed once, with status and work class.
- **S50-2** Retry: the same `landed` update is delivered again; nothing more is observed.
- **S50-3** Non-terminal: an update to `running` observes nothing.
- **S50-4** Store unavailable: `Get` and `SetStatus` fail; `UpdateStatus` does not panic, observes nothing and returns the store error as before.

## Out of scope
Making `OnStatus` idempotent; changing the `Store` interface; `workflow.go`.
