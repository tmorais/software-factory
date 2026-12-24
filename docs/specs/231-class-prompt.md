# Spec 231: implementer prompt matches the work class

| Field | Value |
|---|---|
| Issue | #231 |
| Pillar / ADR | P03 / ADR-0010, ADR-0025 |
| Status | Implemented |

## Problem
The implementer told every Work Order that it was the dependency-upgrade agent and that its goal was to upgrade a
dependency. The same agent serves every work class, so a `feature`, `bugfix` or `refactor` order (self-hosting,
ADR-0025) got a goal that contradicted its task.

## Scope
- **In:** the role and goal in the implementer system prompt follow `work_class`, in both modes.
- **Out:** tools, turn limits, models, budgets, task handling and the package and agent names. The redesign is #208.

## Contract
- `system_prompt(wo, *, local_only=False) -> str` (`factory_agents.dependency_upgrader.agent`) covers every
  `work_class` in `contracts/workorder/v0`. The role line is `You are the factory <work_class> agent.`
- Goals:

  | `work_class` | Goal |
  |---|---|
  | `dependency-upgrade` | upgrade the dependency named in the task to the target version with the smallest correct diff (unchanged) |
  | `bugfix` | do what the task says with the smallest correct diff, and add or keep a test that reproduces the bug |
  | `feature` | do what the task says with the smallest correct diff, and add tests for the new behaviour |
  | `refactor` | do what the task says with the smallest correct diff, without changing behaviour |
  | `cve-patch`, `migration`, `flaky-test` | do what the task says with the smallest correct diff |

- Any other value raises `UnsupportedWorkOrder`. `handler.handle` answers it as a bad request (400), which the
  factory does not retry.
- The rules are the same for every class. Task text never enters the system prompt.

## Scenarios

### S231-1: dependency-upgrade keeps its prompt
- **Given** a `dependency-upgrade` Work Order
- **When** the prompt is built, with or without `local_only`
- **Then** it equals the previous text exactly, except that the default mode also has the tool rule of
  [spec 256](256-agent-tools.md)
- **Test level:** unit

### S231-2: every class gets its own role and goal
- **Given** a Work Order of each class in the v0 schema
- **When** the prompt is built
- **Then** the role names the class and the goal is the one above; only the `dependency-upgrade` prompt mentions a
  dependency or an upgrade
- **Test level:** unit

### S231-3: rules hold for every class and mode
- **Given** a Work Order of each class
- **When** the prompt is built in either mode
- **Then** it has the no-weakened-tests rule, the forbidden paths, the mode's verification rule (including the stop
  after 3 failed attempts in the default mode) and the summary rule
- **Test level:** unit

### S231-4: unknown class is refused
- **Given** a Work Order whose `work_class` is not in the contract
- **When** the implementer is invoked, by default or with role `implement`
- **Then** the request is rejected as a bad payload that names the class, and no model is built
- **Test level:** unit

## Non-functional
The tests call no model. Neither they nor the running configuration proves that a model does better work with
these goals; that needs the golden-set comparison in #208.

## Open questions
None.
