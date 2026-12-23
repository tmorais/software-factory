# Spec 256: code search, partial edits and repository guidance for the implementer

| Field | Value |
|---|---|
| Issue | #256 |
| Pillar / ADR | P03 / ADR-0010, ADR-0014; P07 / ADR-0003 |
| Status | Implemented |

## Problem
The implementer could only list, read and overwrite whole files. With a 16,384-token context that includes 8,192
output tokens, rewriting one 16 KB file uses most of what it has. It was not given the target repository's
`AGENTS.md`.

## Scope
- **In:** `search`, ranged reads and `edit_file` for the implementer; bounded repository guidance in its system
  prompt; one prompt rule on using the tools.
- **Also in:** a risk rule that makes any change to an `AGENTS.md` wait for a person.
- **Out:** code map, compaction and per-stage context budgets (#209); models, budgets, timeouts and retries (#257);
  the agent runner, the workflow and the CI runner.
- **Hybrid writer (`local_only=True`):** same tool names, whole-file `read_file`, same prompt and no guidance; only
  its tool calls now run in order (below). It has two turns and only `write_file`, so a cut read followed by a
  rewrite would delete the rest of the file.

## Contract
All file access is in `factory_agents.kit.workspace.Workspace`. Policy, missing-file and decoding errors come back
from the tools as `REFUSED:` or `ERROR:` text. Lines are split on newlines; numbers start at 1.

- `search(query, path=".")`: literal, case-sensitive text in one line, under a directory or in one file. Results are
  `path:line: text` in path order. It does not follow or open symlinks, opens only regular files, and skips binary
  files, forbidden paths (silently: no name, content or count) and dependency and cache directories below the
  start (`.git`, `node_modules`, `vendor`, virtualenvs, caches).
  Limits: 40 matches, 4,000 characters of results, 160 characters per line, 20,000 entries, 1 MB per file, 32 MB in
  total, 10 seconds, 200-character query. A note says when a limit cut the results or left part unsearched.
- `read_file(path, start_line=None, end_line=None, line_numbers=False)`: at most 8,000 characters per call, of the
  first 5 MB of the file. A cut result ends with a note that gives the next `start_line`.
- `edit_file(path, old, new)`: replaces `old` only when it occurs exactly once, overlaps included. Otherwise nothing
  changes and the error says why. Line endings and file mode are kept; in a CRLF file, `old` and `new` may use
  plain newlines. Files over 5 MB and files that are not UTF-8 are refused.
- `write_file`: refuses to overwrite a file longer than one read returns (8,000 characters). Without this, a model
  that saw a cut read could drop the rest. The hybrid writer is not affected.
- **Order:** both agents run the tool calls of one model turn one after another, in the order asked (Strands
  `SequentialToolExecutor`; its default runs them in parallel).
- **Guidance:** `AGENTS.md` at the workspace root is read once, when the agent is built, only if it is a regular
  file (not a symlink). The first 65,536 characters are considered. The `##` sections whose heading mentions
  commands, tests, invariants, style or conventions are kept; if none does, the whole text is used. The result is
  cut at 4,000 characters with a note. It is added to the system prompt inside `<repository_guidance>` tags, labelled
  as repository content that cannot override the Work Order rules, forbidden paths or verification command.
  It does not change which paths the tools may touch.

- **Review of instruction files:** the rules scorer (`internal/risk/rules`) rates a change to `AGENTS.md`, at the
  root or in any folder, `high` for every work class, so the landing gate asks for a person. This holds where the
  rules scorer is used (`-risk=rules`); the fake scorer reads no paths.

### Why this guidance rule
`num_ctx` 16,384 includes 8,192 output tokens, so about 8,192 tokens are left for input. This repository's
`AGENTS.md` is 11,947 characters, about 3,000 tokens (estimated at 4 characters per token, not measured with a
tokenizer): over a third of the input, much of it for reviewers and coordinators. Cutting the head would keep the
memory-check rules and lose the invariants. The heading filter keeps Commands, Invariants and Style: about 3,200
characters, or 800 tokens (10% of the input budget, 5% of the context).

## Scenarios

### S256-1: search finds text with file and line
- **Given** text files, a binary file, a dependency directory and a FIFO
- **When** the agent searches
- **Then** matches carry path and line, and only regular text files outside skipped directories are searched
- **Test level:** unit

### S256-2: search does not leak or leave the workspace
- **Given** forbidden files, and symlinks to a file and a directory outside the workspace or into a forbidden one
- **When** the agent searches the root, a forbidden path or a path outside
- **Then** no forbidden name or content and no outside content appears, and the direct paths are refused
- **Test level:** unit

### S256-3: search is bounded and says so
- **Given** more matches, longer lines, bigger files or more entries than the limits, or an expired deadline
- **When** the agent searches
- **Then** the output is within bounds and a note says what was cut or not searched
- **Test level:** unit

### S256-4: partial reads
- **Given** a file
- **When** it is read with or without a range and line numbers
- **Then** only the requested lines come back, numbered only when asked, cut results say how to continue, and bad
  ranges, forbidden paths and escapes are refused
- **Test level:** unit

### S256-5: exact unique edit
- **Given** a file where `old` occurs once
- **When** `edit_file` runs
- **Then** only that text changes, and CRLF line endings and the file mode are kept
- **Test level:** unit

### S256-6: an edit that cannot be applied changes nothing
- **Given** `old` missing, repeated, overlapping or empty, a non-UTF-8 file, a forbidden path or an escape
- **When** `edit_file` runs
- **Then** an error the model can act on comes back and every byte is unchanged
- **Test level:** unit

### S256-7: large files are not rewritten whole
- **Given** an existing file longer than one read
- **When** the implementer calls `write_file` on it
- **Then** it is refused and unchanged; new and small files are written
- **Test level:** unit

### S256-8: repository guidance
- **Given** a checked-out `AGENTS.md`
- **When** the implementer is built
- **Then** the prompt holds the bounded, labelled selection, the content cannot close the block, the tools still
  refuse a forbidden `AGENTS.md`, and a missing, symlinked or undecodable file adds nothing
- **Test level:** unit

### S256-9: prompt and tool lists
- **Given** a Work Order
- **When** each mode is built
- **Then** the implementer has the new tools and the search-first rule, and the hybrid writer's prompt and tool list are unchanged
- **Test level:** unit

### S256-10: an instruction file change is high risk
- **Given** a diff that adds, edits, removes or renames an `AGENTS.md` in any folder
- **When** the rules scorer rates it, for any work class
- **Then** the level is `high`; a file that only looks like it (`AGENTS.md.bak`) is not matched
- **Test level:** unit

### S256-11: it is not landed without a person
- **Given** an A3 dependency order that may otherwise land without a person
- **When** its diff also edits `AGENTS.md` and goes through the rules scorer and the Cedar policies
- **Then** the decision is require-human; without that edit it is still allow-land
- **Test level:** unit

### S256-12: tool calls from one turn run one after another
- **Given** a model turn that asks for two changes to the same file
- **When** the implementer or the hybrid writer runs them
- **Then** the second starts after the first ends, so two `edit_file` calls that report success are both in the file
- **Test level:** unit

## Non-functional
P08, invariant 7: no new file access outside `kit/workspace.py`; search is literal, so a hostile query cannot
backtrack. No new dependency.

**Known limit:** Auto-Fix checks out the agent's own branch, so the fix run's guidance comes from that branch: if
the Work Order does not forbid `AGENTS.md` (self-hosting always does), the first run's edit is prompt text for its
own fix run. With the rules scorer, S256-10 still stops that change from landing without a person. Reading the base copy instead is not
done here: only factoryd holds the git metadata (the agent sees just the work tree, and Auto-Fix fetches only the
agent branch), so it needs a new field in the runner-to-agent request and changes on both sides.

## Open questions
None.
