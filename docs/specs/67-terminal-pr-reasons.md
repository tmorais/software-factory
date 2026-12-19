# Spec 67: Terminal reasons on pull requests

| Field | Value |
|---|---|
| Issue | #67 |
| Pillar / ADR | P07 / ADR-0014, ADR-0025 |
| Status | Implemented |

## Problem
[S49-15](49-self-hosting.md#s49-15-a-failed-work-order-explains-itself) requires reviewers to see why work stopped without leaving GitHub.

## Scope
Report failures, halts and rejections on existing open PRs. No new PR, decision API change, cutover or change to landing authority.

## Contract
A versioned Temporal activity calls an optional agent capability ReportTerminal(context.Context, TerminalReport) error.
The HTTP runner uses its existing GitHub identity to read the PR and list and create issue comments.
Console state and terminal audit share the bounded reason. Delivery retries are bounded and exhaustion logs a warning.
No Work Order schema changes.

## Scenarios
### S67-1
Given a PR, when work fails, halts or is rejected, then the report carries the status and Console reason.
Successful and PR-less runs skip reporting. Delivery failure preserves the outcome. Unit tests with Temporal fakes.

### S67-2
Given nested activity diagnostics, retain only the outer workflow failure label, including kill-check wrappers.
For free text, normalize Unicode whitespace before screening for credentials, including authorization values and database URI userinfo.
Redact matching text in full. Otherwise retain up to 500 Unicode code points plus an ellipsis for truncation.
The Console query, terminal audit and GitHub comment must agree. Unit tests use synthetic values and a fake HTTP server.

### S67-3
Given an open PR, when GitHub accepts a comment but the response fails, then a retry checks all comment pages for the run marker and skips a duplicate. Closed PRs receive nothing. Unit tests with a fake GitHub server.
