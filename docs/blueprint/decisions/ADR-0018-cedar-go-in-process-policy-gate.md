# ADR-0018 — Cedar Go as the in-process policy evaluator; policy files as single source of truth

| Field | Value |
|---|---|
| Status | Proposed |
| Door | Two-way (pillar lead) for the library: one package (`internal/policy/cedar`) behind the `playbook.PolicyGate` port. The Cedar language itself was chosen one-way in ADR-0003 |
| Date | 2026-12-11 |
| Deciders | Dir. Factory Platform |
| Pillars affected | P09, P15, P07 |
| Revisit trigger | The `aws` profile's Verified Permissions disagrees with the in-process result on the same policy set and request; or Cedar Go lags a Cedar language feature the policies need (schema validation, `isEmpty`, extensions) |

## Context
- ADR-0003 says the landing decision is Cedar policy evaluated against the exact commit; ADR-0014 amends it: the `local`
  profile runs the same Cedar policies with an in-house evaluator, AgentCore Policy / Verified Permissions only in `aws`.
- Until now the gate was a Go function (`workorder.GreenLaneEligible`) called inline in the workflow, and the
  `forbidden_paths` and test-weakening rules existed only as risk-scorer heuristics.
- Policies must be reviewable by people who do not read Go, and identical in both profiles.

## Decision
We will use **cedar-go v1.9.4** (`github.com/cedar-policy/cedar-go`, Apache-2.0, maintained by the Cedar project),
imported only in `internal/policy/cedar`, to evaluate the policy files in `/policies` (`*.cedar` plus a
`*.cedarschema`), embedded into the binary. The files are the single source of truth in both profiles; `aws` loads the
same files into Verified Permissions (not built here). The gate is a port (`playbook.PolicyGate`) selected with
`factoryd -policy=legacy|cedar` (`FACTORY_POLICY`); `legacy`, the existing Go rule, stays the default.
- Outcomes: `allow-land` (a permit fired, no forbid), `deny` (a forbid fired), `require-human` (nothing fired). The
  determining policy IDs (`@id` annotations) and a hash of the policy set go into the `gate.decided` audit event.
- Fail closed: any evaluation error, unknown outcome, or gate error yields `require-human`, never `allow-land`. The
  kill switch is still checked separately before landing.
- Charter ceilings stay in `charter.go` (`workorder.MaxAutonomy`); they reach Cedar as an entity attribute.
- Changing the workflow's step shape is guarded by `workflow.GetVersion("policy-gate-port")`.

## Options considered
| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| A. Keep the Go rule, port to Cedar only in `aws` | No new dependency | Two policy languages, behavior drift between profiles | Defeats "same policy files" (ADR-0014) |
| B. Call the Cedar Rust CLI / WASM | Reference implementation | Extra binary or runtime in the image, process per decision | Heavier than a Go library |
| C. OPA/Rego | Mature | Different language from AVP/AgentCore Policy | Cannot share files with `aws` |
| **D. cedar-go in process** | Same language as AVP, pure Go, no service, deterministic | Younger than the Rust engine; no in-process schema validation | **Chosen** |

## Consequences
- **Positive:** one reviewable policy file per decision; deny reasons name policies; forbidden-path and test-weakening
  become hard denies at the gate instead of only raising the risk level.
- **Negative / costs:** one more dependency (plus `go-json-experiment/json`); facts (forbidden hits, tests weakened,
  verification changed) are computed in Go by the risk scorer because Cedar cannot glob against attribute values;
  schema is documentation until AVP or the Cedar CLI validates it.
- **Risks and mitigations:** engine divergence between cedar-go and AVP is covered by the shared files plus the parity
  and table tests; a policy typo fails factoryd startup (parse) or evaluates to `require-human` (runtime error).

## Fitness function
- `internal/policy/cedar` tests: table tests over every shipped policy; parity of the Cedar green-lane decision with
  `workorder.GreenLaneEligible` across the full autonomy × risk × ceiling × work-class matrix; evaluation errors never allow.
- `cedar-go` is imported only under `internal/policy/cedar` (to be enforced by the step-13 import guards).

## History
- 2026-12-11: Proposed with local-profile step 9.
