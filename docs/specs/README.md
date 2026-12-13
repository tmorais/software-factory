# Specs (ADR-0024)

A spec says what a feature must do before the code exists, as numbered scenarios that tests prove.

- **When required.** Every new feature or behaviour change needs a spec, written before or with the code.
  Exempt: pure refactors, docs-only changes and dependency bumps. The issue states which exemption applies, and
  the PR body says `Spec: exempt: <reason>`.
- **File.** `docs/specs/<issue>-<slug>.md`, from [`_template.md`](_template.md).
- **Scenario IDs.** `S<issue>-<n>` are stable: never renumber, only append. Every scenario has at least one test
  tagged `// spec: S<issue>-<n>` (Go) or `# spec: S<issue>-<n>` (Python) that asserts its Then clause.
- **Open questions block work.** A spec with open questions is not Approved. Implementation does not start until
  the owner answers them.
- **Linking.** The PR body has a `Spec:` line, and the project's **Spec** field holds the same link
  (`exempt: <reason>` for exempt PRs). The implementer sets it when the PR opens.
- **Review.** The reviewer checks that every scenario has a passing test and that the diff has no behaviour the
  spec omits (`.claude/agents/pr-reviewer.md`, gate 7).
