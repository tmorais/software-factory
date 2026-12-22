# Spec 218: Show the self-hosting kill state in the Console

| Field | Value |
|---|---|
| Issue | [#218](https://github.com/tmorais/software-factory/issues/218) |
| Pillar / ADR | P09 / ADR-0025; consumes spec 156 (`156-review-kill.md`), supports the #116 kill drill |
| Status | Implemented |

## Problem
`GET /v1/system` returns `self_hosting_kill` (spec 156), but the Console System view does not show it. An operator
cannot see that self-target runs are halted, and the #116 kill drill cannot be evidenced there.

## Scope
- **In:** decode `self_hosting_kill` in the Console and show it in the System view's Kill switch section.
- **Out:** any API, policy or workflow change, and any change to the per-class `kill_switch` rows.

## Contract
No endpoint change. The Console reads `self_hosting_kill: {"killed": bool, "error"?: string}`.
It shows the flag as **active** only for a boolean `killed: false` with no `error` key. Everything else shows as
**killed** (invariant 3). A missing, malformed or errored value also says the state is unknown. The flag is not a
work class, so it has its own table next to the per-class rows. State is text; the badge colour only repeats it.

## Scenarios

### S218-1: Active
- **Given** `{"killed": false}`
- **When** the System view renders
- **Then** the self-hosting state reads "active", and it is shown even when no per-class rows are reported.
- **Test level:** unit

### S218-2: Killed
- **Given** `{"killed": true}`
- **When** the System view renders
- **Then** the state reads "killed", with no claim that it is unknown.
- **Test level:** unit

### S218-3: Error
- **Given** an `error` of any value, with any `killed` value
- **When** the System view renders
- **Then** the state reads "killed" and the detail says it is unknown, followed by the server's text when it is a
  non-empty string.
- **Test level:** unit

### S218-4: Missing
- **Given** a response or view input without `self_hosting_kill`
- **When** the System view renders
- **Then** the state reads "killed" and the detail says it is unknown.
- **Test level:** unit

### S218-5: Malformed
- **Given** a `self_hosting_kill` that is not an object, or whose `killed` is not a boolean
- **When** the System view renders
- **Then** the state reads "killed" and the detail says it is unknown.
- **Test level:** unit

### S218-6: Hostile error text is inert
- **Given** an `error` carrying an HTML payload
- **When** the response is decoded and rendered
- **Then** the payload is a text node and no element is created from it.
- **Test level:** unit

## Non-functional
No new dependencies and no extra requests. The table keeps a caption and `scope` on its headers.

## Open questions
None.
