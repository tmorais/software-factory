# Spec 161: Factory review and proof publication

Issue #161 · P09 · ADR-0025 · [Parent #112](112-factory-proof.md)

## Problem
An ordinary proof commit would invalidate the reviewed factory head.

## Scope
Manual coordinator and reviewer instructions only. No cutover or live runs.

## Contract
Use trusted Work Order and forge reads and the #155 and #158 helpers.
The Lander alone merges factory changes.

## Scenarios

### S161-1: Route before mutation (S112-7)
- **Given** ordinary, linked and uncertain PRs
- **When** the coordinator classifies them and the reviewer repeats the check
- **Then** preserve ordinary review, dispatch fresh Sonnet only for a matching
  awaiting-human factory head and hold all uncertainty without mutation.
  After approval route only to a separate publication assignment for the
  same reviewer. Never repeat the decision or mutate the factory PR.
- **Test level:** Python fixture transcript and instruction checks

### S161-2: Reconcile publication (S112-8)
- **Given** trusted recorded approval binding Work Order, repo, PR N, head H and frozen digest D
- **When** the factory reviewer re-enters the routing checklist to publish
  or retry and an independent reviewer verifies the separate tracked publication
- **Then** require identical frozen evidence and H before publication and after
  merge. Hold pending or divergent results. Repair failed Project updates
  idempotently without another publication. Missing, conflicting or mismatched
  evidence blocks entry, including after a failed Project write.
- **Test level:** Python fixture transcript and instruction checks

## Non-functional
Keep raw logs private and use synthetic inputs only.

## Open questions
Owner response on #161 remains a review gate.
