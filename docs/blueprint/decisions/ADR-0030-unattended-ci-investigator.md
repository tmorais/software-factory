# ADR-0030 — Unattended CI investigator that uses the owner's credentials

| Field | Value |
|---|---|
| Status | Accepted |
| Door | Two-way (pillar lead) |
| Date | 2026-12-23 |
| Deciders | Owner ([approval](https://github.com/tmorais/software-factory/pull/314#issuecomment-8011973901), [decision](https://github.com/tmorais/software-factory/pull/314#issuecomment-8013721499), answering [this question](https://github.com/tmorais/software-factory/pull/314#issuecomment-8011820785)) |
| Pillars affected | P11, P08 |
| Revisit trigger | A posted comment leaks a secret or follows injected instructions, the agent needs another tool, the job leaves the owner's machine, or a separate bot identity becomes available |

## Context
CI time of pull requests went from about 4 to 10 minutes and nothing flagged it (#308). Spec 313 measures it against a
P99 objective. The owner asked for a breach to be investigated without anyone starting the work. The only agent login
and GitHub login available for this are the owner's own. The repository is public.

## Decision
We will let an hourly job on the owner's machine run one unattended, read-only Claude agent on a CI P99 breach, using
the owner's `claude` and `gh` logins, and post its proposal as an issue comment under the owner's account.

- **Credentials.** `claude` runs on the owner's login and spends the owner's budget. The script, not the agent, writes
  to GitHub with the owner's `gh` login: one alert issue, at most one breach comment a day and the proposal.
- **No kill-switch check.** The job is outside the factory workflow, so invariant 3 does not cover it.
- **Caps.** 3 USD and 15 minutes per run, 3 runs per issue. No further run while the issue has a proposal.
- **Tools.** Read, Grep and Glob. No shell, edit, web or MCP tools; user, project and local settings, hooks, plugins
  and skills are off. No GitHub token is in its environment.
- **Files.** It works in a temporary export of `origin/main`, confined there by `claude --restricted`.
- **Prompt and reply.** The prompt holds only numbers and job names that `ci.yml` declares. The reply is redacted,
  block-quoted, labelled as agent text, and wording that reads as an owner decision or approval is removed.
- **Where it runs.** From a dedicated checkout that the job moves to `origin/main` before each run.
- **How to stop it.** `launchctl bootout "gui/$(id -u)/com.software-factory.ci-performance"`, then delete the plist
  from `~/Library/LaunchAgents`.

## Options considered

| Option | Pros | Cons | Why not chosen |
|---|---|---|---|
| (a) Run as described | Proposal is ready when the owner looks; small | Owner's credentials used unattended; no kill switch | Chosen |
| (b) Check the kill switch first | One switch stops all agents | The job would depend on the local flagd stack running | Owner chose (a); the caps and `bootout` bound the risk |
| (c) Dashboard and alert only | No unattended credential use | A person has to start every investigation | Owner chose (a) |

## Consequences
- **Positive:** a breach gets a proposed fix without anyone starting it.
- **Negative / costs:** up to 9 USD per issue. Comments from the job carry the owner's name, so they look like the
  owner's to anyone who reads only the author.
- **Risks and mitigations:** repository content could steer the agent (it has no tool that writes or connects out, and
  its reply is redacted and quoted). Redaction works on known patterns and can miss a secret. File confinement rests on
  the CLI's `--restricted` mode and is not tested here. Managed settings still apply to the run. Nothing applies a
  proposal automatically.

## Fitness function
Spec 313 scenarios S313-12 to S313-18 pass in CI: the tool list is exactly Read, Grep and Glob, the caps hold, the
prompt and the posted comment keep their limits. Target: no issue with more than 3 agent runs and no posted comment
holding a secret or reading as an owner decision. Guardrail: any change to the tools, caps or prompt inputs amends
this ADR.

## Kill criterion (if Experimental)
Not experimental.

## History
None.
