# Orca hybrid pilot: frontier decisions, local execution

This is an opt-in development workflow for a disposable Software Factory worktree, not a change to the factory runtime or merge policy. The [Work Order boundary](../decisions/ADR-0001-aidlc-as-plan-contract.md), [Temporal orchestration](../decisions/ADR-0007-temporal-durable-orchestration.md), [factory-mode harness](../decisions/ADR-0010-strands-agents-for-factory-mode.md), and [review and proof gates](../decisions/ADR-0024-spec-driven-features-and-proof-of-work.md) still apply. The pilot does not advance the [self-hosting cutover](../../specs/49-self-hosting.md).

| Stage | Default | Handoff |
| --- | --- | --- |
| Intake | A deterministic command collects status; Claude resolves prioritization or dependencies only when needed. | One issue or pilot task with scope and acceptance criteria. |
| Plan | Codex read-only for ambiguous, cross-cutting or multi-file work. For a fully specified small task, use the spec as the plan. | Base SHA, allowed paths, non-goals, scenario IDs where applicable, test commands and stop conditions. |
| Implement | One local Qwen worker, no cloud fallback, in the selected Orca worktree. | Scoped patch; stop on out-of-scope files, unclear criteria or exhausted budget. |
| Verify | Operator runs deterministic checks locally, with no model. | Base SHA, exact patch hash, commands, results and selected failure excerpts. |
| Review | Fresh read-only Claude session sees the plan, relevant diff and evidence. | Advisory `APPROVE`, `CHANGES_REQUESTED` or `BLOCK` for that exact patch. |

The pilot does not create GitHub issues, push, open PRs, or merge. Do not use the factory's A0 workflow to simulate this no-push run. For production delivery, keep existing issue, spec, reviewer, CI and merge rules intact.

## Run the regression pilot in an isolated Orca worktree

1. Create an Orca worktree from the intended base SHA and open a terminal there. Do not copy credentials, MCP settings, or untracked files from another checkout.
2. On the Mac, with the `qwen3.5:9b-mlx` model already downloaded, start a separate Ollama instance on loopback. Do not change your system-wide Ollama configuration.

   ```sh
   OLLAMA_HOST=127.0.0.1:11439 OLLAMA_NO_CLOUD=1 \
     OLLAMA_CONTEXT_LENGTH=8192 OLLAMA_NUM_PARALLEL=1 \
     OLLAMA_MAX_LOADED_MODELS=1 ollama serve
   ```

3. Opt in to the scoped profile from the root of the isolated worktree. Do not overwrite an existing OpenCode configuration. On the original pilot worktree the local copy is already present.

   ```sh
   test ! -e opencode.json && test ! -e opencode.jsonc &&
     cp tools/hybrid-pilot/opencode.jsonc opencode.jsonc
   opencode --standalone models
   ```

   The inventory must show only `pilot-local/qwen`. The sample limits editing to `console/test/format.test.mjs`, disallows shell, code execution, web and MCP, and caps the build agent at two model steps. This is an application policy, not an OS sandbox. Stop rather than falling back to a cloud provider. The test file is already included in the pilot commit; do not overwrite it to repeat verification. Run a new coding experiment in another disposable worktree with an explicit allowed path and task.

4. Run the deterministic verifier:

   ```sh
   bash tools/hybrid-pilot/verify-console.sh
   ```

   The script uses the lockfile and the existing npm cache without fetching dependencies. Keep raw logs local. Give the reviewer only the approved task/plan, exact diff, base SHA plus patch digest, and a compact result summary. No missing or skipped check counts as a pass.

## Observed pilot

At base `f4a5b9a`, the Console baseline was 36 tests. The OpenCode/Qwen worker added three tests for timestamp formatting and produced a valid patch; its loop was stopped when it continued working after the edit. The local runner passed **39/39**. A separate Claude session returned **APPROVE**. That is a local advisory review, not hosted CI or a merge decision. A direct one-call Qwen alternative was faster but generated simulated test output instead of valid source; it was not used. The two-step cap was configured and accepted by OpenCode after the pilot; worker behavior with that cap was not re-benchmarked.

Record usage by role (input, output, cache reads and writes when reported), retry count, elapsed time and local model runtime. Report estimated API-equivalent cost separately from actual charges; treat missing subscription cost data as unknown, not zero. Compare cost per approved patch and first-review return rate on comparable tasks before promoting the route. This single run does not establish savings.
