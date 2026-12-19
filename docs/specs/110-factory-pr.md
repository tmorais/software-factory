# Spec 110: Link factory PRs to their source

| Field | Value |
|---|---|
| Issue | #110 |
| Pillar / ADR | P13 / ADR-0025, ADR-0021, ADR-0024 |
| Status | Draft |

## Problem
The HTTP runner drops the compiler's source references, leaving the work-item check without a local issue (S49-1, S49-2).

## Scope
HTTP Run and Auto-Fix for tmorais/software-factory. Approval, labels and intent pointers remain compiler inputs. Live qualification, existing PR repair and cutover are outside this change.

## Contract
Before execution require one canonical issue:tmorais/software-factory#N and one spec:docs/specs/N-slug.md in plan.contracts. N is positive decimal without leading zeros. Use the compiler slug grammar. Other interfaces are independent. Emit only trusted linkage and the Work Order ID on self PRs. Auto-Fix pushes to the same branch without editing the PR.

## Scenarios

### S110-1: Open and fix a linked PR
- **Given** an approved feature compiled with its class label and intent pointer
- **When** the runner opens a PR and fixes failed checks
- **Then** the body has exactly one local closing line and matching Spec line despite agent text, and the same PR retains both as its head advances
- **Test level:** unit with isolated Git and HTTP fakes

### S110-2: Reject invalid sources
- **Given** missing, duplicate, foreign, malformed or mismatched references
- **When** Run or Auto-Fix receives the order
- **Then** a non-retryable error precedes workspace preparation and agent or forge calls
- **Test level:** unit

### S110-3: Preserve other targets
- **Given** a sandbox order without source contracts
- **When** it opens a PR
- **Then** it keeps the existing summary without automatic issue linkage
- **Test level:** unit

## Open questions
None.
