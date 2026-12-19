# Task Diary for verification work

Start a session with [the recurring lessons](lessons.md). Follow a citation before applying a suggestion. For a particular issue, inspect its attempts, for example with `jq '.[] | select(.issue == 54)' docs/diary/tasks.json`.

## Capture and refresh

The normal independent review produces sanitized evidence in `docs/proofs/pr-N/`. Leave those files to the reviewer. For future tasks the extractor recognizes an issue reference such as `Issue #123` in the first four lines of PROOF.md, a Markdown table headed `Command | Exit | Result` with explicit numeric exits, and Go results in pg.log and e2e.log. Each PR contributes one diary. A retry can have its own row. Never supply session transcripts, environment dumps or credentials.

Refresh after new reviewed logs land, or before planning work from a stale snapshot. From the repository root run

```sh
python3 agents/src/factory_agents/diary.py
git diff -- docs/diary
```

The stdlib command replaces [tasks.json](tasks.json), then reads that snapshot to rebuild [lessons.md](lessons.md). Review changed links and applicability before proposing a refresh in a tracked PR. No scheduler, network, model or policy update is involved. A snapshot excludes its own later review. Repeat with the same inputs for byte-identical output. Removed evidence drops out on refresh.

## Reading the evidence

- Each JSON record has numeric PR and issue IDs and an attempts array. A null issue excludes that record from recurrence. Sources resolve under the PR folder with one-based line numbers. The order reflects extraction, not necessarily execution time. A null reason means the extractor has no supported explanation.
- The five command slots cover lint, unit, e2e, Postgres and console. An unknown exit can mean missing data, an unsupported format or an inapplicable suite. A zero exit can include skips. Log tails establish only the named store test or Temporal package result. They cannot establish a suite exit or a merge.
- The synthesis agent checks a fixed catalog of practices. It counts each linked issue once per practice and cites one example. Three distinct issues qualify. Database follow-up also requires a passing store contract in the same PR. The race check requires an explicit passing targeted command. Port selection and JSON counting are observations of methods, not proof of effectiveness.
- These are lower bounds from retained review artifacts. The extractor ignores unfamiliar phrasing and other files. Extend the allowlist with a sanitized fixture and test before trusting a new signal. Suggestions remain advisory under P13-D01/D02. For a proposed fix, replay the original and at least three similar cases per P13-D03.

## Review of the initial snapshot

The 31 issue histories through PR #146 show four practices. The four race runs span API events and workflow work, so select packages based on the change. The three database follow-ups have independent store-test log entries. Those entries alone cannot demonstrate that every skip ran.

Eight issues report separate JSON counting. Only [#87](../proofs/pr-88/PROOF.md#L13) explicitly names a GOFLAGS conflict. [#89](../proofs/pr-90/PROOF.md#L18) describes a related global JSON formatting failure without naming the setting. Of ten issues showing dedicated database ports, only [#54](../proofs/pr-56/PROOF.md#L8) explicitly records a collision followed by recovery. Do not interpret practice counts as failure rates.

Based on [Memory synthesis from execution logs](https://github.com/nibzard/awesome-agentic-patterns/blob/main/patterns/memory-synthesis-from-execution-logs.md) and [P13](../blueprint/pillars/P13-self-improvement-loops.md).
