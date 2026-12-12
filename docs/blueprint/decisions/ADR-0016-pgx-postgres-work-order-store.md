# ADR-0016 — pgx v5 for the local Postgres Work Order store

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way (pillar lead) — one package (`internal/workorder/pgstore`) behind the `workorder.Store` interface; swapping the driver touches nothing else |
| Date | 2026-12-11 |
| Deciders | Dir. Factory Platform |
| Pillars affected | P03, P09 |
| Revisit trigger | A second Postgres-backed adapter (audit sink, step 8) needs something pgx does not give, or `database/sql` portability becomes a requirement (e.g. a non-Postgres store) |

## Context
- ADR-0014 puts the `local` profile's Work Order store in Postgres in Compose (in-memory for tests); `aws` uses DynamoDB.
  Until now only the in-memory store existed, so records were lost on every factoryd restart and the Factory Console
  (ADR-0015) had nothing durable to read.
- The store needs four statements (insert-if-absent, get, update, migrations) and a connection pool shared by the
  API and the worker. No ORM, no query builder.
- Go has two mainstream Postgres drivers: `jackc/pgx` (native protocol, own pool, also a `database/sql` driver) and
  `lib/pq` (`database/sql` only, in maintenance mode, its README points to pgx).

See also [ADR-0017](ADR-0017-dynamodb-nosql-alternative-for-the-store.md) (proposed): DynamoDB / DynamoDB Local as the NoSQL alternative.

## Decision
We will use **pgx v5** (`github.com/jackc/pgx/v5`, MIT) with its native `pgxpool` API, imported only in
`internal/workorder/pgstore`, and apply embedded, versioned SQL migrations at startup under a Postgres advisory lock.

## Options considered
| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| pgx v5, native API | Maintained, de facto standard; pool built in; native `jsonb`/`timestamptz`; good errors | Postgres-only API | Chosen |
| pgx via `database/sql` | Driver-agnostic surface | Extra layer, weaker types, no benefit with one database | No second database planned |
| `lib/pq` | Small, stdlib-shaped | Maintenance mode; upstream recommends pgx | Not maintained forward |
| Migration tool (golang-migrate, goose) | CLI, down migrations | Another dependency for one table | Embedded files + version table are enough now; revisit with step 8 |

## Consequences
- **Positive:** Work Orders survive factoryd restarts on the local profile; one shared contract suite
  (`internal/workorder/storetest`) holds the memory and Postgres stores to the same semantics.
- **Negative / costs:** One more service in Compose and in the CI `go` job; a hand-rolled migrator (forward-only).
- **Risks and mitigations:** Postgres reachable by the agent would let it rewrite status → Postgres sits on its own
  `store` network that only factoryd joins, and its host port binds to 127.0.0.1. The Compose password is local-only,
  not a production credential (AGENTS.md invariant 8).

## Fitness function
- CI runs the store contract suite against both the memory store and a Postgres service container (`make test-pg`),
  and fails if the Postgres variant is skipped.
- `pgx` is imported only under `internal/workorder/pgstore` (to be enforced by the step-13 import guards).

## History
- 2026-12-11: Proposed with local-profile step 7.
