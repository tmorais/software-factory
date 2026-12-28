# Spec 258: golden evaluation tasks

Issue: #258 (first slice of #202, used by #251). Pillar: P06. ADRs: ADR-0024, ADR-0014.
Status: Approved (owner approved the issue for M1 on 2026-12-23).

## Problem
No fixed set of tasks shows whether a model, prompt or tool change makes the factory's agent better.

## Contract
- `evals/tasks.json` holds 10 tasks (feature, bugfix, refactor; Go and Python). Each names a starting tree under
  `evals/trees/`, the Work Order `units` the agent sees, `max_usd` and `timeout_s`. The tree fixes the visible
  `verify` command and the `hidden_verify` command. Hidden files are in `evals/hidden/<id>/`, the reference
  solution in `evals/solutions/<id>.json`.
- `python -m factory_agents.evals.runner` runs each task through `dependency_upgrader.handler` (the `-agent=http`
  single-implementer path, not hybrid routing), with the factory's prompt, tools, budget guard and workspace.
- A real run puts every agent attempt and every check in its own short-lived container. There is no host mode.
- A failed visible check is retried with the factory's Auto-Fix wording, at most 3 times, within the task's budget
  and time limit. Hidden checks run once, on a copy of the final tree, and are never fed back.
- Output: `results.json` and `results.md`. Per task: result, visible, hidden, attempts, input, output and cached
  tokens, list-price cost (each request priced on its own, `list_usd`), the cost the factory would charge (`cost_usd`,
  from run totals, so never lower; it drives the budget and the spend cap), wall time, diff size (files, lines added, removed). The run records provider, model,
  image ID and a digest of the task set, so only comparable runs are compared.

## Scenarios
### S258-1: task set is solvable
- **Given** each task's starting tree
- **Then** the visible checks pass and the hidden checks fail on it, and both pass with the reference solution.

### S258-2: hidden checks and solutions are out of reach
- **Given** a run
- **Then** nothing sent to the agent (workspace, prompt, messages, tool output, container input) has hidden or
  solution content.

### S258-3: one record per task
- **Given** a task that runs
- **Then** its record has every field above, and only statuses, numbers and exception type names (no agent text).

### S258-4: visible retry only
- **Given** a failing visible check
- **Then** the next attempt gets the visible check output and the remaining budget, on the tree the last one left.

### S258-5: spend and time limits
- **Given** a paid run; `--max-total-usd` is a finite positive number
- **Then** a task starts only if spend so far plus its `max_usd` fits the run cap; the rest are `skipped`.
- A task stopped by its budget, during an attempt or before a retry, is `budget`, not `failed`; `list_usd` and
  `cost_usd` both show the spend at the stop.
- A task stopped by another run limit (spec 159) without a passing tree is `limit`; it is not retried.
- The model is not called again once an attempt's spend is over what the task has left.
- A task past its time limit is `timeout`: its container ends itself and reports the usage it has. A timed-out attempt returns no tree, so the diff is the
  last finished attempt's. An unknown or
  timed-out spend is charged the larger of the task's `max_usd` and what is known, and marked estimated.
- A runner stopped by SIGINT, SIGTERM or SIGHUP removes the running container. One that is killed outright leaves a
  container that still ends at its own deadline.

### S258-6: paid runs are explicit
- **Given** a provider other than local Ollama
- **Then** the runner refuses to start without `--paid` and `FACTORY_MODEL_ID`.

### S258-7: the API key stays out of the container configuration and away from agent-written code
- **Given** `ANTHROPIC_API_KEY` in the runner's environment
- **Then** it is sent to the agent container on stdin with the request and handed to the model client only.
- It is not part of any container's configuration, is never sent to a check container, and processes that run
  agent-written code do not receive it.

### S258-8: the agent's network holds only its proxy
- **Given** a network that is not internal, or has anything but the proxy attached
- **Then** the runner refuses to start an agent on it.

## Non-functional
- Containers: read-only root, no capabilities, `no-new-privileges`, no healthcheck, no bind mounts; trees travel as
  tar over stdin and stdout. Checks have no network and no model settings. The agent container is on the evals' own
  internal network with an egress-allow-listed proxy (ADR-0020).
- Returned trees are untrusted: only regular files with relative, non-escaping names are kept.
- The spend limits are approximate. The request in flight when the budget is passed, or when time runs out, is not
  bounded or (on a timeout) counted; a container that does not answer at all is charged `max_usd` whatever it spent.
  A check of the network happens before each attempt, not during it. The key's own spend limit is the hard stop.
- Ollama cost is a nominal list price and does not count toward the run cap.
- The checks run the agent's code in their own process tree; a deliberately cheating model could forge a pass.
  Read the diffs before relying on a surprising result.

## Open questions
None.
