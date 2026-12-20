# Spec 155: Stage and verify sanitized factory proof bytes

| Field | Value |
|---|---|
| Issue | #155 under #112 |
| Pillar / ADR | P09 / ADR-0025, ADR-0024, ADR-0022 |
| Status | Approved (parent spec `docs/specs/112-factory-proof.md`, S112-1/2/8) |

## Problem
A factory PR lands through the factory, so the reviewer cannot push the proof to it. The proof is staged privately,
sanitized, frozen and hashed; the approval carries that digest; a separate docs-only PR later publishes the same
bytes. Nothing today stages those bytes, refuses unsafe evidence or proves that the published blob equals the one the
approval named.

## Scope
- **In:** `scripts/factory_proof.py` with `stage_proof` and `verify_publication` (plus a small CLI), reusing
  `scripts/sanitize_proof.py` (`refusal`, `run`). Tests in `agents/tests/test_factory_proof.py` use synthetic bytes
  and a temporary trusted repo root.
- **Out:** the review decision and its HTTP submission (#158), kill state (#156), routing and guardrail edits (#161),
  opening the publication PR, writing the Project Proof field, any live write or self-target run. Callers pass the
  current forge head and the published blob in; this module makes no network call.

## Contract
- `stage_proof(pr: int, head: str, hosts: Sequence[str] = ()) -> Bundle` works on `.proofs/pr-<pr>/<head>/` under the
  trusted repo root (`sanitize_proof.REPO_ROOT`). `head` must be 40 lowercase hex, `pr` a positive int.
- `Bundle(path, pr, head, digest, files)`: `digest` is the lowercase hex SHA256 of the exact sanitized `PROOF.md`
  bytes; `files` maps each relative path to its SHA256.
- `verify_publication(bundle, blob, current_head) -> str` returns the digest when `current_head == bundle.head`, the
  staged files still hash as recorded, and `blob` equals the staged `PROOF.md` byte for byte and by digest.
- Any failure raises `ProofError` with a safe message (never file contents). CLI: `stage --pr N --head H --manifest M` writes every file's SHA256 to new file M outside the bundle and prints the
  digest on its last line; `verify --pr N --head H --digest D --manifest M --blob FILE --current-head H2` (D is the digest recorded with the approval); exit 0 ok, 1 refused.

## Scenarios
### S155-1: Stage, sanitize and freeze
- **Given** a staged directory with PROOF.md (containing a removable canary and a trailing newline) and gate logs
- **When** `stage_proof` runs
- **Then** the directory is sanitized in place and re-checked clean, files become read-only, and the digest is the
  SHA256 of the exact sanitized PROOF.md bytes including the trailing newline
- **Test level:** unit

### S155-2: Refuse unsafe evidence before hashing
- **Given** an escaping or symlinked path, a bad head, an absent or empty PROOF.md, a non-text file, a hard-linked file, a file the
  sanitizer skips (any `.git` path), an unreadable directory or regular log (S182-1), a sanitizer error or residual sensitive data
- **When** `stage_proof` runs
- **Then** it raises `ProofError`, never computes a digest, and no message contains the evidence
- **Test level:** unit

### S155-3: Publication matches the frozen bytes
- **Given** a staged bundle, a published blob identical to PROOF.md and an unchanged factory head
- **When** `verify_publication` runs
- **Then** it returns the digest
- **Test level:** unit

### S155-4: Discrepancies are refused
- **Given** a tampered, truncated or missing blob (interrupted or pending publication), a moved head or a staged file
  changed after freezing or unreadable during verification (S182-2)
- **When** `verify_publication` runs
- **Then** it raises `ProofError`; nothing is rewritten
- **Test level:** unit

#### S183-1: Reject malformed manifest structure
- **Given** a non-object JSON manifest or a missing or non-object `files` mapping
- **When** the `verify` CLI loads the manifest
- **Then** it exits 1 with a safe diagnostic and no traceback or manifest contents
- **Test level:** unit

### S155-5: Duplicate retries are idempotent
- **Given** a successful verification
- **When** it is repeated, or a refused one is retried after the blob is completed
- **Then** the result is the same digest and the staged bytes are unchanged
- **Test level:** unit

## Non-functional
Stdlib only; no network, credentials, AWS or model calls. Messages name paths and rules, never contents (ADR-0015
rule 3). Raw evidence stays in the reviewer's private `.proofs/` copy; only the sanitized bundle is hashed.

## Open questions
None. Whether the publication PR may touch `docs/proofs/` is #161's owner decision, not this child's.
