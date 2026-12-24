# Spec 320: One authentication rule for Work Order submission and decisions

| Field | Value |
|---|---|
| Issue | #320 |
| Pillar / ADR | P09 / ADR-0022, ADR-0025 |
| Status | Proposed |

## Problem
Work Order submission and decisions need one rule for who may call them, for every target repository.

## Scope
`POST /v1/workorders` and `POST /v1/workorders/{id}/decision` on factoryd, and every caller of them in this repository.
Extends [spec 69](69-decision-identity.md), which defines the tokens and their digests. Service isolation in the local
stack (#298) is out of scope.

## Contract
- Both routes need exactly one `Authorization: Bearer <token>` header. A missing or malformed one is 401; an unknown
  token is 403. An unset digest disables its identity; equal owner and reviewer digests disable both.
- Submit and decide take the owner token, or the reviewer token for feature, refactor and bugfix at A0 through A2.
- `by` in a decision is the token's identity: `owner` or `agent://reviewer/pr-reviewer@software-factory`, else 403.
- The token is checked before the body is read or the store is used. Reviewer scope needs the Work Order (the submitted
  one, or the stored one for a decision) and `by` needs the body, so those two checks follow it.
- Each 401 and 403 is audited before it is answered: `workorder.denied` for submit, `gate.human-denied` for decisions,
  with no caller text. A refusal of a recognised token holder, owner or reviewer, is always recorded. For callers with
  no recognised token each route records the first per status in a minute and counts the rest, as intake does
  (S278-24). Without the record the answer is 503.
- `head_sha` and `proof_ref` stay required for `tmorais/software-factory` only.
- `GET` routes and `POST /v1/workorders:validate` need no token.
- Clients pass the token on stdin or from the Keychain, never on a command line. No container is given a token; only
  factoryd is given the digests.
- Local stacks started by `make up-app`, `make up-otel`, `make run` or `scripts/console-demo.sh` use the configured
  owner digest. With none configured they generate a throwaway token for that stack in a git-ignored file. That token
  is a full owner token: set your own digest on any stack that holds real credentials.

## Scenarios

### S320-1: Owner submits
- **Given** a configured owner digest
- **When** a Work Order is submitted with the owner token
- **Then** 202 and one run starts.
- **Test level:** unit (HTTP)

### S320-2: Submission refused
- **Given** configured owner and reviewer digests
- **When** the header is missing, malformed or repeated, or the token is unknown
- **Then** 401 or 403, no record and no run.
- **Test level:** unit (HTTP)

### S320-3: Decision identity and scope
- **Given** a waiting Work Order for any target repository
- **When** a decision is sent
- **Then** the owner, or the reviewer within scope, gets 202 with `by` set to its identity. A missing or unknown token,
  a reviewer out of scope or a different `by` is refused and nothing is signalled.
- **Test level:** unit (HTTP)

### S320-4: No digest configured
- **Given** no digest, or equal digests
- **When** either route is called
- **Then** it is refused.
- **Test level:** unit (HTTP)

### S320-5: Token checked first
- **Given** a store that must not be used
- **When** a refused token is sent with a malformed body or an unknown ID
- **Then** 401 or 403.
- **Test level:** unit (HTTP)

### S320-6: Bounded refusal records
- **Given** repeated refused calls
- **When** they fall within one window
- **Then** for callers with no recognised token one event per route and status is recorded; each refusal of the owner or
  reviewer is recorded with its actor. No event holds caller text, and an unavailable audit answers 503.
- **Test level:** unit (HTTP)

### S320-7: Read and validate routes
- **Given** no token
- **When** a `GET` route or `POST /v1/workorders:validate` is called
- **Then** it answers without a token.
- **Test level:** unit (HTTP)

### S320-8: Token handling in local tooling
- **Given** the local tooling
- **When** it prepares a stack and calls factoryd
- **Then** the token file is private and git-ignored, a configured digest wins over the throwaway one, the token is in no
  command line, only factoryd receives digests, and `make demo-create` stays one command. A digest line in the env file
  may carry `export` or leading spaces; one that cannot be read stops the target and no token is generated.
- **Test level:** unit (scripts, Compose contract), compose-demo

### S320-9: Stack workloads
- **Given** a running local stack
- **When** a workload without a token calls either route
- **Then** it gets no accepted response.
- **Test level:** `make egress-check`

### S320-10: Reviewer submits within scope
- **Given** a configured reviewer digest
- **When** the reviewer token submits feature, refactor or bugfix at A0 through A2, or anything else
- **Then** 202 within scope; otherwise 403, audited, with no record and no run.
- **Test level:** unit (HTTP)

## Open questions
The CI workflow and the rule itself are covered by the `needs-human` question on #320.
