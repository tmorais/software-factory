# Proofs of work (ADR-0024)

Every PR the reviewer agent approves leaves a proof the owner can audit later.

- **Who writes it.** Only the reviewer agent. Implementers never edit `docs/proofs/`; a PR that does fails
  review gate 1.
- **Layout.** One directory per PR, `pr-<N>/`, holding `PROOF.md` and trimmed, sanitized logs
  (`lint.log`, `unit.log`, `e2e.log`, `pg.log`).
- **`PROOF.md`.** PR, issue, reviewed SHA and toolchain; command results; the spec trace (scenario, test, result);
  CI run links; the gate checklist.
- **Sanitized.** The reviewer runs `python3 scripts/sanitize_proof.py docs/proofs/pr-<N>/` before committing. It
  redacts tokens, keys, credentialed DSNs, auth headers, home paths, emails and hostnames, and fails if residue
  remains. CI runs `python3 scripts/sanitize_proof.py --check docs/proofs` on every push.
- **Raw logs stay local.** Full, unredacted logs live in the gitignored `.proofs/` directory on the reviewer's
  machine. They are never uploaded anywhere.
- **Linking.** The reviewer commits the proof to the PR branch, so it merges with the squash. After the merge it
  sets the project's **Proof** field to `PROOF.md` on `main`.
