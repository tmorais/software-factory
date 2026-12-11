# 04 — VP Question Bank

**Version:** 0.1 · **Owner:** VP Engineering · **Status:** Living document

The questions a VP of Engineering must be able to answer before funding each wave. Each question links to the pillar
that owns the answer. An unanswered question at a wave gate is a blocker, not a footnote.

**Status key:** Open · Answered (link to evidence) · Deferred (with date)

## Strategy and economics

| # | Question | Why it matters | Owner | Status |
|---|---|---|---|---|
| Q1 | What is the unit of value: landed change, outcome shipped, or toil hour removed? | Determines every ROI claim | P11 | Open |
| Q2 | What is our baseline cost per landed change today (human + CI + review)? | Without it, "50% cheaper" is unfalsifiable | P12 | Open |
| Q3 | Which 5 work classes represent the most toil hours, and how many hours? | Picks the first lights-out classes on evidence | P15 | Open |
| Q4 | What share of engineering capacity do we intend to redirect, and to what? | Uber's mix shifted to features (14%→36%); ours must be a choice | P01 | Open |
| Q5 | What do we stop doing if the factory works? (tools, processes, headcount plans) | Savings that are not harvested do not exist | VP | Open |

## Architecture and platform

| # | Question | Why it matters | Owner | Status |
|---|---|---|---|---|
| Q6 | What is the Work Order schema, and who versions it? | It is the only contract between plan and execution | P02 | Open |
| Q7 | Do agents run in our accounts (Runtime Instances / EKS) or AWS-managed microVMs, per data class? | Sets isolation, cost and latency envelope | P03 | Open |
| Q8 | How do agents get cross-repo context without reading the whole monorepo per session? | Context cost and quality scale with codebase size | P05 | Open |
| Q9 | What is the merge queue's capacity at 2× PR volume, and what breaks first? | Uber's queue went from 10 min to 3.5 h | P07 | Open |
| Q10 | What is the risk-score model, who trains it, and how is it audited? | Green lane is only as safe as the score | P07 | Open |

## Security and governance

| # | Question | Why it matters | Owner | Status |
|---|---|---|---|---|
| Q11 | Is an agent a principal in SCM, CI and deploy, distinct from the human who started it? | Attribution and least privilege | P08 | Open |
| Q12 | What is the containment boundary if an agent is prompt-injected via a dependency or issue text? | Agents read untrusted input by design | P08 | Open |
| Q13 | Which actions are forbidden to agents regardless of class? | The charter needs hard edges | P15 | Open |
| Q14 | Can we reconstruct, for any production change, who/what decided, planned, wrote, verified and approved it? | Audit and incident forensics | P09 | Open |
| Q15 | Who can raise a work class's autonomy level, and who can pull the kill switch? | Separation of duties | P15 | Open |

## People and change

| # | Question | Why it matters | Owner | Status |
|---|---|---|---|---|
| Q16 | How does career growth work when agents write most code? | Retention of senior talent | P14 | Open |
| Q17 | How do reviewers keep skill when bots approve 40% of changes? | Skill atrophy is a latent risk | P14 | Open |
| Q18 | What does an AI Champion own, and how much of their time is protected? | Uber's model relies on forward-deployed champions | P14 | Open |
| Q19 | How do we prevent budget design from suppressing good work? | Uber observed self-censorship | P12 | Open |
| Q20 | What will we tell engineers about headcount, and when? | Trust determines adoption depth | VP | Open |

## Platform build (added v0.2)

| # | Question | Why it matters | Owner | Status |
|---|---|---|---|---|
| Q21 | Can AgentCore Gateway front LiteLLM as a custom model target? | Decides whether budgets live in one place (ADR-0009) | ML Platform | Open |
| Q22 | Is a SaaS CI control plane (Buildkite) acceptable for build metadata? | Residency and vendor risk (ADR-0011) | Security Eng. | Open |
| Q23 | Who is on call for Temporal, Argo CD and flagd, and at what SLO? | Self-hosted OSS is production-critical (ADR-0006/0007/0012) | SRE | Open |
| Q24 | How many engineers build the factory agent kit on Strands, and what is the parity deadline? | Strands-everywhere is a 12-week bet (ADR-0010) | Factory Platform | Open |
| Q25 | Which monorepo pilots submitqueue, and are we willing to contribute upstream? | Maturity risk of a pre-release OSS queue (ADR-0008) | Code Infra | Open |
