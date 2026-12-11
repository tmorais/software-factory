# P08 — Security & Agent Identity

| Field | Value |
|---|---|
| Accountable | Director, Security Engineering |
| Responsible | Security Engineering, Identity Platform, Factory Platform |
| Consulted | Legal/Privacy, SRE, Architecture Council |
| Status | Proposed |
| Version | 0.1 |
| Last reviewed | 2026-12-10 |
| Next review | 2027-03-10 |
| Related | ADR-0002, ADR-0003, P03, P09, P15 |

## 1. What this pillar decides
What an agent is (as a principal), what it may touch, how it is contained, how untrusted input is handled, and how
the software supply chain stays intact when agents write most changes.

## 2. Signals from the sources
- **Uber:** Agent Guardrails as a platform block; agent identity "in progress"; review harness has no shell, no writes, no
  checkout; fixer must never delete tests or overwrite commits.
- **AI-DLC:** Guard Policy (strict/relaxed/off) for plan re-approval, review freeze, state transitions, reviewer read scope;
  human-presence guard; personas cannot nest delegation; keys/tokens typed into descriptions are masked in state.
- **AWS:** AgentCore Identity (workload identities created per runtime, OAuth 2.0 tokens, API keys, KMS-signed private key JWT,
  references to Secrets Manager); Gateway inbound/outbound auth and interceptors; Policy in Cedar enforced at the gateway,
  with session binding and identity propagation across Gateway → Runtime → Gateway; resource-based policies for Runtime,
  Gateway and Memory; Organizations resource control policies; AWS Security Agent for design review, code review and pentest.

## 3. Drivers and constraints
- **Constraint:** No standing human credentials inside agent sessions; no long-lived secrets in harness config.
- **Constraint:** Every agent action is attributable to an agent principal *and* the human or signal that started it.
- **Constraint:** Agents read untrusted text (issues, dependencies, web) by design — assume prompt injection.
- **Driver:** Least privilege without killing usefulness.

## 4. Decisions

| ID | Decision | Status | Door | Confidence | Revisit when |
|---|---|---|---|---|---|
| P08-D01 | Agent-as-principal: each factory agent has a workload identity per tenant; acts *on behalf of* a requester | Proposed | One-way | High | — |
| P08-D02 | All tool and model access through AgentCore Gateway; Cedar policy per tool × work class × autonomy level; local-profile exception in ADR-0014 | Proposed | One-way | High | — |
| P08-D03 | Sandboxed execution: microVM/devpod per session, egress allow-list, no prod credentials in build sessions | Proposed | One-way | High | — |
| P08-D04 | Prompt-injection containment: untrusted-input tagging, tool-call interceptors, no write tools in sessions that read untrusted web content | Proposed | Two-way | Medium | Red-team bypass found |
| P08-D05 | Agent commits are signed by the agent principal; provenance (SLSA-style) attached to every artefact | Proposed | One-way | High | — |
| P08-D06 | Hard-forbidden actions for agents regardless of class (list below) enforced in policy | Proposed | One-way | High | — |

### P08-D01 — Identity model

```
requester (human SSO | signal: CVE feed, incident, schedule)
   └─ starts Work Order ─> agent principal: agent://factory/<agent>@<org>/<team>
          ├─ SCM identity: bot account per agent×org, commits signed
          ├─ AgentCore Identity: workload identity → scoped OAuth tokens for tools
          ├─ AWS: IAM role assumed per session, session tags {tenant, work_order, class}
          └─ approval principal (separate): green-lane approver — cannot author
```
Separation of duties: an author principal can never approve its own change; the green-lane approver cannot push code.

### P08-D06 — Forbidden for agents (all classes, all levels)
Change CODEOWNERS, branch protection, CI/CD definitions or factory policy files · disable, delete or relax tests · touch
secrets stores or IAM outside sandbox · force-push or rewrite history · merge without queue · access production data ·
modify audit or telemetry pipelines · install unregistered skills, tools or MCP servers.

## 5. Reference implementation on AWS
- **Identity:** AgentCore Identity workload identities; IAM roles with session tags; KMS-signed JWT client auth; Secrets Manager references.
- **Policy:** AgentCore Policy (Cedar) at Gateway; interceptors (Lambda) for argument validation and untrusted-content tagging.
- **Isolation:** AgentCore Runtime microVMs or Runtime Instances in dedicated VPCs; VPC endpoints; egress via proxy allow-list.
- **Org guardrails:** SCPs and AgentCore resource control policies per OU; resource-based policies on Runtime/Gateway/Memory.
- **Supply chain:** Signed commits, artefact signing (AWS Signer), SBOM per build, dependency allow-list for agent-added packages.
- **Testing:** AWS Security Agent pentests on release candidates; quarterly agent red-team exercise.

## 6. Fitness functions

| Function | Target | Guardrail | Source |
|---|---|---|---|
| Agent actions with full attribution (principal + requester + Work Order) | 100% | — | Audit store |
| Tool calls outside Gateway | 0 | — | VPC flow logs, egress proxy |
| Policy violations blocked / attempted | 100% blocked | Developer friction tickets trend down | Policy logs |
| Red-team injection success rate | ↓ each quarter | — | Red-team report |
| Mean time to revoke an agent principal | < 5 min | — | Identity runbook drills |

## 7. Open questions
1. Bot account per agent × org or per agent × team? (SCM licensing and audit granularity) (Q11)
2. Can agents read production telemetry for incident work, and through which redaction layer? (Q12)
3. Who approves new MCP servers into the registry?

## 8. Sequencing and ownership

| Wave | Deliverable | A | R | Exit criterion |
|---|---|---|---|---|
| W0 | Agent principal model; gateway-only tool access for pilots; forbidden-action policy v1 | Dir. SecEng | SecEng, FP | 100% pilot runs attributed |
| W1 | Signed agent commits; egress allow-list; interceptors | Dir. SecEng | SecEng | Zero tool calls outside gateway |
| W2 | Provenance on all factory artefacts; first red-team exercise | Dir. SecEng | SecEng | Findings triaged |
| W3 | Continuous pentest on release candidates (AWS Security Agent); revocation drills | Dir. SecEng | SecEng, SRE | Revocation < 5 min |

## 9. Changelog

| Version | Date | Change | Decision IDs |
|---|---|---|---|
| 0.1 | 2026-12-10 | Initial baseline | D01–D06 |
