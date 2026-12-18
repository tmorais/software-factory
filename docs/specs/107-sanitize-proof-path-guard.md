# Spec 107: sanitize_proof.py refuses an empty, root or home path

| Field | Value |
|---|---|
| Issue | #107 |
| Pillar / ADR | P09 / ADR-0022, ADR-0024 |
| Status | Approved |

## Problem
During the review of PR #106 a failed `git checkout` left a path variable empty and
`python3 scripts/sanitize_proof.py /` ran in place for about two minutes. In place mode rewrites files, so files
outside the repo may have been edited. The script accepted any existing directory.

## Scope
- **In:** a path guard in `scripts/sanitize_proof.py` for both in-place and `--check` modes; the reviewer's proof
  chain aborting on an empty worktree or PR variable (`.claude/agents/pr-reviewer.md`); tests.
- **Out:** changing redaction rules or the residue scan. This touches a reviewer guardrail (ADR-0022).

## Contract interfaces
- `sanitize_proof.py [--check] <dir>`: `<dir>` is resolved (symlinks and `..`) and must be a directory strictly
  inside this repo's `docs/proofs/` or `.proofs/` (the repo is the one that holds the script). `--check` is
  read-only, so it also accepts those two roots themselves; in-place mode does not.
- Otherwise exit 2, message `sanitize_proof: <reason>` on stderr, no file is read for rewriting or written.
- Symlinked files inside the directory are skipped, so a link cannot redirect a write outside it.

## Scenarios
### S107-1: empty argument is refused
- **Given** an empty or blank `<dir>` argument
- **When** the script runs, in place or with `--check`
- **Then** it exits 2 with "empty path" and writes nothing
- **Test level:** unit (`agents/tests/test_reviewer_parallel_safety.py`)

### S107-2: root and home are refused
- **Given** `/` or the user's home directory (also via `..` or a symlink)
- **When** the script runs in either mode
- **Then** it exits 2 naming the root or home directory, and writes nothing
- **Test level:** unit, with `HOME` pointed at a temp directory holding a canary file

### S107-3: non-directories and directories outside the proof roots are refused
- **Given** a regular file, a missing path, a directory outside `docs/proofs/` and `.proofs/`, `docs/proofs/`
  itself, or a symlink under `docs/proofs/` that points outside
- **When** the script runs in either mode
- **Then** it exits 2 and the canary file with residue is unchanged
- **Test level:** unit, using a copy of the script in a temp repo layout

### S107-4: valid proof directories behave as before
- **Given** a directory under `docs/proofs/` or `.proofs/` with a secret
- **When** the script runs in place, then with `--check`
- **Then** the secret is redacted, exit 0 (clean) or 1 (residue) as before
- **Test level:** unit

### S107-5: the commit chain stops on a refused path
- **Given** the chain `sanitize && --check && echo COMMIT` with an empty path variable
- **When** it runs
- **Then** it exits non-zero and never prints COMMIT
- **Test level:** unit

### S107-6: CI scans the whole proof tree with --check
- **Given** CI runs `sanitize_proof.py --check docs/proofs` (the root itself)
- **When** the tree is clean, or holds residue
- **Then** `--check` exits 0 on clean and 1 on residue and never writes; in-place mode on the same root still
  exits 2
- **Test level:** unit

## Non-functional
Python 3.12 stdlib only. No model calls.

## Open questions
None.
