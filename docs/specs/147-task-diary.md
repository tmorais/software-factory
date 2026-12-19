# Spec 147 — Task Diary

| Field | Value |
|---|---|
| Issue | #147 |
| Pillar / ADR | P13-D01/D02 / ADR-0014, ADR-0024 |
| Status | Implemented |

## Problem
Review logs record verification work and occasional recoveries. Future sessions need traceable lessons without ingesting transcripts.

## Scope
Offline review evidence only. No changes to review, prompts, policies or runtime agents.

## Contract
Rebuild a JSON snapshot and advisory Markdown from sanitized PR proofs. Group by linked issue. Only known signals and numeric references may leave the extractor. A successful observation is scoped to its command or test.

## Scenarios

### S147-1 — Evidence and recovery
- **Given** reviewer commands, incident notes and test logs
- **When** extracted
- **Then** preserve observed outcomes, evidenced reasons and line references.
- **Test level** unit

### S147-2 — Incomplete or hostile input
- **Given** missing, malformed, unlinked or sensitive records
- **When** rebuilt
- **Then** unsupported outcomes remain unknown and no free text escapes.
- **Test level** unit

### S147-3 — Recurrence
- **Given** repeated runs and multiple PRs per issue
- **When** synthesized
- **Then** publish only signals supported by three distinct issues with counts, citations and regression ideas.
- **Test level** unit

### S147-4 — Refresh
- **Given** a snapshot
- **When** rebuilt with identical or changed sources
- **Then** identical inputs yield identical bytes and new evidence appears on refresh.
- **Test level** unit

## Non-functional
No model, network or clock dependencies.

## Open questions
None.
