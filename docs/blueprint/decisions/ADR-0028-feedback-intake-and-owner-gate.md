# ADR-0028 — Feedback intake: a private inbox with an owner gate, stored in a local DynamoDB-compatible database

| Field | Value |
|---|---|
| Status | Accepted |
| Door | Two-way (pillar lead) for the inbox and its storage. Removing the owner gate for any source or class needs its own ADR |
| Date | 2026-12-23 |
| Deciders | Owner ([decision](https://github.com/tmorais/software-factory/issues/278#issuecomment-7994021719)) |
| Pillars affected | P02 (planning), P08 (untrusted input), P10 (signals), P13 (paper cuts) |
| Revisit trigger | More than 100 signals a week; the owner spends more than 5 minutes per decision; or the aws-profile milestone |

## Context
- P10-D04 plans signal-to-Work-Order routing for chartered signals, without human triage. P13-D01 plans paper-cut routing.
  Neither is built. The owner wants feedback from several sources to feed planning, behind a human gate at first (#278).
- The unit of work is a GitHub issue (ADR-0021). The compiler already turns an issue and an Approved spec into a Work Order
  (spec 70).
- This repo is public. Raw feedback can hold customer data, stack traces or vulnerability details.
- Feedback is untrusted text (P08). In 2026 an AI triage bot with shell access was steered through
  [an issue title](https://adnanthekhan.com/posts/clinejection).
- The owner chose a NoSQL store with the DynamoDB API for the inbox. ADR-0017 kept DynamoDB Local out of the default stack.

**Local engines compared (checked 2026-12-23).**

| | DynamoDB Local 3.3.2 | ExtendDB 1.3.0, SQLite dev image |
|---|---|---|
| Licence | Proprietary. The bundled text says: "You may not use the Software if you do not have an AWS account in good standing" | Apache-2.0, in the image label and the repo |
| Maintainer | AWS | [AWS, as an open-source project](https://github.com/ExtendDB/extenddb), separate from the DynamoDB service |
| Image size | 828 MB | 147 MB |
| Named volume | Not writable by the image's user at a new path. Needs an ownership step | Works. Data survived deleting and recreating the container |
| Credentials | Any value is accepted | Requests are signed and checked. A wrong secret and the public example key were both refused |
| Transactions, conditional writes, index | Documented. Not run here, because of the licence | Tested. 25 parallel transactions on one item lost no update |
| Maturity | Long established | 1.0 released 2026-11-18. The project calls the dev image "not the production image" |

ADR-0014 asks for a `local` profile that uses open source and needs no AWS account. DynamoDB Local's licence conflicts with that.

## Decision
We will collect feedback in a private inbox, let only the owner turn a candidate into a GitHub issue, and store the inbox in
a local database that speaks the DynamoDB API.

1. **Output.** An approved candidate becomes an issue. The Work Order schema and `charter.go` do not change.
2. **Gates.** The owner decides on candidates, and approves the spec of any work that came from one. ADR-0025's delegation to
   the reviewer covers neither.
3. **Publishing.** Only text the owner approved is published. Raw feedback stays in the inbox and is deleted 90 days after
   the candidate closes.
4. **Storage.** An `intake.Store` interface has an in-memory version for tests and one DynamoDB-API adapter in
   `internal/intake/aws`. Work Orders, the audit log and the merge lock stay on Postgres.
5. **Engine.** ExtendDB, pinned by digest, in an optional `intake` Compose profile. The adapter uses
   only the DynamoDB API, so another engine can replace it.
6. **AWS safety.** The adapter builds its client from an explicit local endpoint and a key generated for this machine. It never
   loads the default AWS configuration and refuses any endpoint that is not local.
7. **Import guard.** `cmd/factoryd` may reach the AWS SDK through the adapter. It may not import the SDK itself.
8. **Kill switch.** `factory-kill-intake` stops publishing, polling and model calls. An unreadable flag counts as on.
9. **Models.** A triage model may suggest. It gets no tools and no credentials, and cannot change a candidate's state. Its
   spend is capped at 2 USD nominal a day.

This amends ADR-0017 for the inbox only. The Work Order store in `aws` is still decided at that milestone.

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| Private inbox, issue as output (chosen) | Raw data stays local. Works with today's issue, spec and compiler path | We own a small state machine. No UI at first | n/a |
| GitHub issues as the inbox | Almost no code | Raw feedback would be public | Privacy |
| Private GitHub repo as the inbox | Free UI and notifications | Customer data leaves the machine. A label does not show who decided | Fallback if the CLI is too slow |
| Signal straight to a Work Order | Shortest path | No human gate | Later, for chartered classes |
| Postgres for the inbox | Already running, has text search | Relational store | Owner decision |
| DynamoDB Local | Built by the DynamoDB team | Licence needs an AWS account. Larger image | Conflicts with ADR-0014 |
| MongoDB | Flexible queries | New technology under SSPL, which OSI does not approve | Licence |

## Consequences
- **Positive:** Every piece of work that came from feedback has recorded evidence and an owner decision. Many reports of one
  problem cost one decision.
- **Negative / costs:** A second local database, and the AWS SDK as a new Go dependency. No text search. The inbox and the audit
  log cannot share a transaction.
- **Risks and mitigations:**
  - The inbox data is lost → published issues carry a marker, and the compiler refuses a marked issue with no candidate (slice B).
  - An approval is not audited → the candidate keeps the event until the audit sink accepts it. Publishing waits.
  - ExtendDB is young → pinned digest, one contract suite for every store, and an adapter that also runs on other engines.
  - Real AWS credentials are used by mistake → decision 6, with a test that plants them.

## Fitness function
- Zero issues published without a recorded owner decision.
- One contract suite passes on every `intake.Store`. It fails, and never skips, when the database is missing.
- The no-AWS CI job stays green.
- False candidates are at most 10% per source, the P10-D04 limit.

## Kill criterion (if Experimental)
Not experimental.

## History
- 2026-12-23: proposed (#278). The engine changed from DynamoDB Local to ExtendDB during drafting, because of the licence.
- 2026-12-23: accepted ([owner decision](https://github.com/tmorais/software-factory/issues/278#issuecomment-7994021719)).
