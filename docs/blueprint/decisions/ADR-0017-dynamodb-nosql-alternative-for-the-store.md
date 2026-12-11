# ADR-0017 — DynamoDB as the NoSQL alternative for the Work Order store and audit index

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way (pillar lead) — every option sits behind `workorder.Store` and `playbook.AuditSink`; an adapter swap touches one package and `factoryd` wiring |
| Date | 2026-12-11 |
| Deciders | Dir. Factory Platform, Dir. SRE, Security Engineering |
| Pillars affected | P01, P03, P09, P10 |
| Revisit trigger | The aws-profile milestone (first `factory-control` store provisioned); or a console filter that Postgres serves with an index but DynamoDB would need a new GSI or a scan; or a multi-Region active-active requirement for the control plane |

## Context
- **The question.** Could the factory use NoSQL instead of Postgres: DynamoDB Local for the `local` profile and Amazon
  DynamoDB for `aws`? This ADR evaluates it for later review. Nothing is built.
- **What the blueprint says today.**
  - ADR-0014 ("Profiles by port") already names **DynamoDB** as the `aws` Work Order store and Postgres in Compose for
    `local`. `internal/workorder/store.go` repeats it ("Production target: DynamoDB in factory-control"). That row
    stands unless this ADR is accepted. If accepted, this ADR amends it.
  - ADR-0006 puts data on AWS managed stores (Aurora, DynamoDB, Neptune, S3). ADR-0007 already runs **Aurora
    PostgreSQL** in `factory-control` for Temporal persistence and visibility (`platform/00-build-stack.md`).
  - Audit in `aws` is **Firehose → S3 Object Lock (compliance mode) → Athena** (P09, `00-build-stack.md`). Local-profile
    step 8 adds a hash-chained, append-only audit table in Postgres. It is tamper-evident, not tamper-proof
    (`platform/01-local-profile.md`, "Known gaps"). Neither Postgres nor DynamoDB is the `aws` evidence store.
  - ADR-0016 built `internal/workorder/pgstore` (pgx v5). One contract suite, `internal/workorder/storetest`, holds the
    memory and Postgres stores to the same semantics. CI runs it against a Postgres service container.
  - ADR-0014 rule 1 and invariant 9: AWS SDKs only in `aws` adapter packages. Its fitness function: a CI job with
    **no AWS credentials** and egress to `*.amazonaws.com` blocked runs `make test`, `make test-e2e` and the demo.
- **Access patterns the store must serve.**

  | # | Operation | Semantics (from `store.go`, storetest, ADR-0015) |
  |---|---|---|
  | A1 | `Create(wo)` | Insert if absent; existing ID → `ErrConflict`, existing record untouched |
  | A2 | `Get(id)` | Strongly consistent read; missing → `ErrNotFound` |
  | A3 | `SetStatus(id, s, runID)` | Missing → `ErrNotFound`; empty `runID` keeps the previous one; bumps `updated_at` |
  | A4 | `List(status, class, repo, since, limit, cursor)` | Newest first, cursor-paged (ADR-0015 `GET /v1/workorders`). **Not on the interface yet** |
  | A5 | Audit `Append(ev)` | Hash chain: `hash = H(prev_hash ‖ canonical(ev))`; idempotent on event ID; no update or delete |
  | A6 | Audit `Timeline(woID)` | Ordered events per Work Order (ADR-0015 `/timeline`) |
  | A7 | Audit `Verify(woID)` | Recompute the chain; report the first broken link |

- **DynamoDB facts (checked 2026-12-11).**
  - Conditional writes give insert-if-absent (`attribute_not_exists`). `TransactWriteItems` groups up to 100 actions
    and 4 MB, all-or-nothing, serializable against single-item writes. A `ClientRequestToken` makes it idempotent
    for **10 minutes** ([API reference](https://docs.aws.amazon.com/amazondynamodb/latest/APIReference/API_TransactWriteItems.html),
    [transactions guide](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/transaction-apis.html)).
  - Items up to 400 KB. 20 GSIs per table by default
    ([quotas](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/ServiceQuotas.html)). GSI reads are
    eventually consistent only. `Query`/`Scan` pages stop at 1 MB.
  - Transactions are ACID only within one Region. Global tables do not carry transactions across Regions
    ([transactions guide](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/transaction-apis.html)).
  - PITR: continuous backups, 1–35 day recovery window
    ([PITR](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/Point-in-time-recovery.html)).
    Streams deliver change records, but stream consumers must not assume transaction atomicity or ordering.
  - On-demand capacity bills per request with no idle floor. There is no native append-only or WORM mode: IAM can
    deny `UpdateItem`/`DeleteItem`, but an admin can still change items.
- **DynamoDB Local facts (checked 2026-12-11).**
  - Official image `amazon/dynamodb-local` (Docker Hub, verified publisher; Java-based, v3.x current)
    ([download and run](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/DynamoDBLocal.DownloadingAndRunning.html),
    [Docker Hub](https://hub.docker.com/r/amazon/dynamodb-local)). Works offline.
  - The SDK still needs **an access key and a Region** (dummy values; since v2.0.0 the key may only hold letters and
    digits), and an **endpoint override**. A `-disableTelemetry` flag exists.
  - Gaps vs. the service ([usage notes](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/DynamoDBLocal.UsageNotes.html)):
    no PITR; no IAM, accounts or Regions; never throws `TransactionConflictException`; scans are sequential (no
    parallel scan); table names are case-insensitive; no tagging; shard behavior of Streams differs; index query size
    is computed on the whole item. TTL fidelity is not documented: **unverified**.
  - License: AWS distributes it free for development and testing; the docs pages checked do not state an OSI license.
    **Verify the bundled license text before adoption.**

## Decision
We will keep `workorder.Store` and `playbook.AuditSink` as the seam, keep **Postgres for the `local` profile** (no
DynamoDB Local in the default stack), require any `dynamostore` adapter to pass the same `storetest` (and the step-8
audit contract suite), and **decide DynamoDB vs. Aurora PostgreSQL for the `aws` Work Order store at the aws-profile
milestone** against the criteria below, instead of treating ADR-0014's DynamoDB row as settled.

## How each access pattern maps

| # | Postgres (`pgstore`, step 8) | DynamoDB (single-table sketch) |
|---|---|---|
| A1 | `INSERT … ON CONFLICT DO NOTHING`; zero rows → `ErrConflict` | `PutItem` `PK=WO#<id>, SK=META`, condition `attribute_not_exists(PK)`; `ConditionalCheckFailed` → `ErrConflict` |
| A2 | `SELECT … WHERE id=$1` | `GetItem` with `ConsistentRead=true` |
| A3 | `UPDATE … SET status, run_id=COALESCE(NULLIF($3,''), run_id), updated_at` | `UpdateItem` with condition `attribute_exists(PK)`; `run_id` set only when non-empty; also rewrites GSI keys |
| A4 | One table, B-tree indexes on `(status, updated_at)`, `(repo, updated_at)`, `(class, updated_at)`; any filter combination in one `WHERE`; keyset cursor | One GSI per filter: `GSI1 PK=STATUS#<s> SK=<updated_at>#<id>`, `GSI2 PK=REPO#<repo>`, `GSI3 PK=CLASS#<c>`; "all, newest first" needs a sharded `GSI4 PK=ALL#<n>` (no single hot partition). Combined filters = one GSI + `FilterExpression` (pays for filtered-out reads) or a composite GSI per combination. Cursor = `LastEvaluatedKey`. GSI reads are eventually consistent |
| A5 | One transaction: `SELECT … FROM audit_head WHERE wo_id=$1 FOR UPDATE`, insert event (`event_id` unique → idempotent), update head. `REVOKE UPDATE, DELETE` on the events table | `TransactWriteItems`: `Put PK=WO#<id>, SK=EV#<seq>` with `attribute_not_exists(PK)` + `Update PK=WO#<id>, SK=HEAD` with condition `seq = :expected`, set `seq+1, hash`. Chain **per Work Order** so no global head becomes a hot item. Idempotency: a `Put` on `PK=EVID#<event_id>` in the same transaction (the 10-minute token alone is too short for retries across worker restarts). IAM denies `UpdateItem`/`DeleteItem` on `EV#` items |
| A6 | `SELECT … WHERE wo_id=$1 ORDER BY seq` | `Query PK=WO#<id>, begins_with(SK,'EV#')` |
| A7 | Recompute over A6 in factoryd | Same, over A6 |

Both stores give the same guarantees for A1–A3 and A5–A7. They differ on A4: Postgres adds an index per new console
filter; DynamoDB adds a GSI (or a scan) per filter, decided up front.

## Local profile: DynamoDB Local vs. Postgres
Using DynamoDB Local means `aws-sdk-go-v2` in the `local` profile, which collides with ADR-0014 rule 1 and its fitness
function:
- The CI job asserts *no AWS credentials*; DynamoDB Local requires (dummy) ones.
- The SDK's default credential chain reads environment, `~/.aws` and IMDS. On a developer laptop it can pick up **real**
  credentials and send signed requests to the local endpoint. Any adapter that talks to DynamoDB Local must force a
  static dummy provider and an explicit endpoint inside the adapter, and refuse to start otherwise.
- The container must run with `-disableTelemetry` so the egress-blocked job stays clean.
- It adds a Java container (~230 MB image) next to Postgres, which step 8 (audit) and later Temporal persistence also
  use. DynamoDB Local would not replace Postgres in Compose; it would add a second database.
- Fidelity is partial (no transaction conflicts, no IAM, no PITR), so it cannot prove the `aws` behavior anyway: the
  contract suite proves semantics, a real-table smoke test in the `aws` account proves the service.

Options for the local profile:
1. **Postgres behind `workorder.Store`, shared `storetest` (current, recommended).** No AWS SDK, no credentials.
2. **`dynamostore` confined to an `aws` adapter package, selected by flag** (`-store=dynamo`), tested against DynamoDB
   Local only in a separate opt-in CI job, never in the no-AWS job. Allowed by rule 1 if the import guard treats the
   package as `aws`. Useful if `aws` picks DynamoDB.
3. **DynamoDB Local as the default local store.** Breaks the fitness function as written and doubles databases in
   Compose. Not recommended.

## Production (`aws`): DynamoDB vs. Aurora PostgreSQL

| Concern | DynamoDB | Aurora PostgreSQL |
|---|---|---|
| Ops | Serverless; no patching, failover or connection pools | Managed, but instances, versions, failover and pool sizing (pgx) to run. **Already run** for Temporal (ADR-0007) |
| Cost shape | On-demand per request, no idle floor; GSIs multiply write cost | A schema in the existing cluster: near-zero marginal cost until load needs its own cluster |
| Multi-Region | Global tables, active-active; transactions are Region-local | Aurora Global Database: one writer Region, read replicas, managed failover |
| Console queries (A4) | Access patterns fixed up front; new filter = new GSI or scan | Ad-hoc filters, joins with audit, keyset paging; matches ADR-0015's open filter set |
| Audit evidence | No native append-only; IAM-deny only. Evidence stays in S3 Object Lock (P09) | Same: table is an index; evidence stays in S3 Object Lock |
| Code reuse | New adapter, AWS SDK, new contract runs | `pgstore` and the step-8 audit sink unchanged; DSN and IAM auth only |
| Local parity | DynamoDB Local (partial, needs SDK + dummy creds) | Postgres in Compose (same engine family) |

Aurora DSQL is a later candidate for multi-Region Postgres, but `pgstore` runs its migrations in one transaction under
`pg_advisory_xact_lock`; DSQL allows one DDL per transaction, no mixed DDL and DML, and 3,000 rows per transaction
([DSQL compatibility](https://docs.aws.amazon.com/aurora-dsql/latest/userguide/working-with-postgresql-compatibility-unsupported-features.html)),
so the migrator would have to change.

**Current lean (for the milestone review):** Aurora PostgreSQL, because the cluster already exists, the console needs
flexible filters, and the local and `aws` adapters would be the same code. **Pick DynamoDB instead if** the control plane
must be active-active in several Regions, Work Order write rates outgrow one Aurora writer, or the platform team wants
no relational dependency outside Temporal.

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| **Postgres local; `aws` store decided at the milestone; one contract suite (recommended)** | No AWS SDK locally; keeps ADR-0014's fitness function; one seam; any adapter proves the same semantics | Leaves ADR-0014's DynamoDB row open until the milestone | **Recommended** |
| Postgres local, DynamoDB in `aws` (ADR-0014 as written) | Serverless prod store; no idle cost | Two adapters to keep in step; console filters fixed up front; local never exercises the prod engine | Not rejected; one of the two milestone outcomes |
| Postgres in both (Aurora in `aws`) | One adapter; Aurora already run; flexible console queries | Writer-Region bound; pool and failover to run | Not rejected; current lean at the milestone |
| DynamoDB Local + DynamoDB in both | One engine family across profiles | AWS SDK and dummy creds in `local`; breaks ADR-0014 fitness function; Java container plus Postgres still needed (audit, Temporal); partial fidelity | Cost to the local-first rule exceeds the parity gained |
| DynamoDB as audit evidence store | Managed, cheap appends | No WORM; P09 already chose S3 Object Lock | Evidence stays in S3 Object Lock; tables are indexes only |

## Consequences
- **Positive:** The local profile keeps zero AWS dependencies. The `aws` store choice is made with real load and
  Region requirements in hand, not now.
- **Negative / costs:** ADR-0014's "Work Order store: DynamoDB" row is reopened, which leaves the `aws` design one
  decision short until the milestone. If DynamoDB wins, a second adapter and a GSI design for `List` are needed.
- **Risks and mitigations:**
  - Semantics drift between adapters → every adapter runs `storetest` and the audit contract suite; CI fails if a
    variant is skipped (as ADR-0016 does for Postgres).
  - A `dynamostore` leaking the SDK into `local` → import guards (step 13) treat it as an `aws` package; the default
    `make test` job never builds it with credentials.
  - Real AWS credentials picked up by a local DynamoDB run → static dummy provider and explicit endpoint enforced in
    the adapter; start-up fails without both.
  - Adding `List` to the interface → define it once, with ADR-0015's filters, in `storetest` before either backend
    implements it.

## Fitness function
- Every `workorder.Store` and `AuditSink` implementation passes the same contract suites; CI fails if any variant is
  skipped.
- The ADR-0014 job (no AWS credentials, `*.amazonaws.com` blocked) stays green; `aws-sdk-go-v2` appears only in packages
  the import guard lists as `aws`.
- At the milestone: p99 `GET /v1/workorders` with any ADR-0015 filter ≤ 200 ms at 10× expected Work Order volume on the
  chosen backend, with no full-table scan.

## History
- 2026-12-11: Proposed for future review, alongside local-profile steps 7 (Postgres store, ADR-0016) and 8 (audit sink).
