# Spec 70: Work Order compiler from issue + spec

| Field | Value |
|---|---|
| Issue | #70 (sub-issue of #49) |
| Pillar / ADR | P13 / ADR-0001, ADR-0003, ADR-0024 |
| Status | Approved |

## Problem
Self-hosting (#49, `docs/specs/49-self-hosting.md`) needs a way to turn an Approved spec and its issue into a valid
Work Order for this repo without writing the JSON by hand. This is cutover exit row 7. The compiler is deterministic
and makes no model call.

## Scope
- **In:** `internal/wocompile` and `cmd/wocompile`, plus `make wo-from-spec`. Reads the spec file and the issue
  (`gh issue view --json`, or a JSON issue file). Emits Work Order JSON. Creates or validates the aidlc
  pointer record.
- **Out:** submitting the Work Order to the API; allocating the next free `wo-<year>-<seq>` id (the caller passes `-id`);
  checking that the issue is on the project with Pillar, ADR and Step set;
  any Work Order or schema change (invariant 1). Those need the API, `gh project` or a later slice.
- **Defaults (ADR-0025, #61).** Budget per class, forbidden paths and initial autonomy default to
  the values in spec 49. The compiler accepts operator configuration via `-config` JSON. Compiling
  a plan does not authorize its execution or override the repo's A0–A2 waiver.
  The model stays in factoryd configuration (`FACTORY_MODEL_PROVIDER`).

## Contract
```
make wo-from-spec ISSUE=<n> SPEC=docs/specs/<n>-<slug>.md WO_ID=wo-YYYY-NNNNNN [OUT=file] [ISSUE_FILE=f] [CONFIG=f]
go run ./cmd/wocompile -issue N -spec path -id wo-... [-issue-file f] [-config f] [-out f] [-root dir] [-created-at RFC3339]
```
Exit 0 prints the Work Order (or writes `-out`). Any refusal exits 1 with a reason on stderr and writes nothing,
including no pointer record.

| Work Order field | Value |
|---|---|
| `schema_version`, `id` | `v0`, the `-id` flag |
| `tenant`, `target` | `tmorais/factory/software-factory`, `tmorais/software-factory` on `main` (config) |
| `work_class` | the single class label on the issue |
| `autonomy_level` | `A2`, or the configured level when it is within `workorder.MaxAutonomy` |
| `intent_ref` | `aidlc/spaces/factory/intents/<issue>-<slug>` (`<slug>` from the spec file name) |
| `plan.units` | one unit per scenario in spec order, then `Spec: <path>` |
| `plan.contracts` | `spec:<path>`, `issue:<repo>#<n>` (for example `issue:tmorais/software-factory#70`) |
| `plan.verification_command` | `make verify` |
| `policy.risk_ceiling` | `medium`; `low` for dependency-upgrade, cve-patch, flaky-test |
| `policy.forbidden_paths` | the "always" set, then the "first cutover" set of spec 49 section 2 |
| `policy.budget` | tier `self`; `max_usd` feature 15, refactor 15, bugfix 8, dependency-upgrade 5, cve-patch 5, flaky-test 5. A class with no budget (migration) is always refused |
| `provenance` | `human`, `agent://factory/self-hosting@software-factory` |

Spec format read: a `Status` table row; an `## Open questions` section (empty or "None" means none); a
`## Scenarios` section with `### S<issue>-<n>: title` blocks carrying `**Given**`, `**When**`, `**Then**` and
`**Test level:**` bullets.

Pointer record: `aidlc/spaces/factory/intents/<issue>-<slug>/README.md` links the spec and the issue. Created when
missing, validated when present.

## Scenarios

### S70-1: valid spec and issue compile to a valid Work Order
- **Given** an Approved spec with scenarios and an issue labelled `feature`
- **When** the compiler runs
- **Then** the output conforms to the JSON Schema and passes `workorder.Validate`; `autonomy_level` is `A2`
- **Test level:** unit

### S70-2: scenarios become plan units
- **Given** a spec with scenarios `S70-1..k`
- **When** the compiler runs
- **Then** `plan.units` has one unit per scenario in order, each with its ID, title, Given, When, Then, the test tag
  and level, followed by a final `Spec: <path>` unit; `plan.contracts` holds `spec:<path>` and `issue:<repo>#<n>` (for example `issue:tmorais/software-factory#70`)
- **Test level:** unit

### S70-3: verification command is make verify
- **Given** any compilable input
- **When** the compiler runs
- **Then** `plan.verification_command` is `make verify`
- **Test level:** unit

### S70-4: forbidden paths include the guardrail sets
- **Given** the default configuration
- **When** the compiler runs
- **Then** `policy.forbidden_paths` contains every "always" path and every "first cutover" path, without duplicates, even if configured lists are empty. Custom paths are additive
- **Test level:** unit

### S70-5: budget follows the work class
- **Given** issues labelled feature, refactor, bugfix, dependency-upgrade, cve-patch, flaky-test and migration
- **When** the compiler runs
- **Then** `max_usd` is 15, 15, 8, 5, 5, 5 and a refusal naming the class for migration; a configured budget can lower the default but cannot exceed the ADR-0025 class cap or fund migration
- **Test level:** unit

### S70-6: intent_ref and pointer record
- **Given** issue 70 and spec `docs/specs/70-wo-compiler.md`
- **When** the compiler runs
- **Then** `intent_ref` is `aidlc/spaces/factory/intents/70-wo-compiler` and matches the schema pattern; the pointer body
  links the spec and the issue; an existing pointer must have exactly one `- Issue: #70` line and one
  `- Spec: [docs/specs/70-wo-compiler.md](../../../../../docs/specs/70-wo-compiler.md)` line.
  Prose cannot substitute for either field. Extra inline links outside the free-form intent heading are refused (#198).
- **Test level:** unit (the CLI creates the file when missing)

### S70-7: unapproved or questioned spec is refused
- **Given** a spec with Status Draft, or an Approved spec with an open question
- **When** the compiler runs
- **Then** it returns an error naming the status or the open questions and emits nothing
- **Test level:** unit

### S70-8: missing scenarios are refused
- **Given** a spec with no Scenarios section, or a section with no `### S<issue>-<n>` blocks, or a scenario without a
  Given, When, Then or Test level
- **When** the compiler runs
- **Then** it returns an error naming what is missing
- **Test level:** unit

### S70-9: autonomy above the charter ceiling is refused
- **Given** a feature issue and a configured autonomy of A3 (or a bugfix at A4)
- **When** the compiler runs
- **Then** it returns an error naming the ceiling from `workorder.MaxAutonomy`; a bugfix at A3 compiles
- **Test level:** unit

### S70-10: output is deterministic
- **Given** the same inputs
- **When** the compiler runs twice
- **Then** the JSON bytes are identical and carry no clock or random value (no `created_at` unless `-created-at` is given)
- **Test level:** unit

### S70-11: no secrets or environment values in the output
- **Given** an environment holding a variable named like a secret, and a spec or issue text that contains its value or
  a token-shaped string (including fine-grained GitHub tokens), checked before JSON escaping
- **When** the compiler runs
- **Then** it refuses; with an ordinary environment the output contains no environment value
- **Test level:** unit

### S70-12: bad issue input is refused
- **Given** an issue with no class label, with two class labels, a spec file for another issue or JSON whose number differs from `-issue`
- **When** the compiler runs
- **Then** it returns an error and emits nothing
- **Test level:** unit

### S70-13: Preflight before output (#201, ADR-0025, S49-17, S114-17)
- **Given** a valid spec and issue, including a local issue file
- **When** the CLI or `make wo-from-spec` runs
- **Then** require successful completed checks on factory `main` (go, agents, compose-demo, images, egress, agent-image
  from ci.yml) and a clear global kill flag, plus a clear self-hosting flag for the factory target.
  Read GitHub with `gh` and local flagd with `curl` on port 8013. A failed, missing, pending or
  unreadable result exits nonzero naming the check or flag on stderr before writing a pointer or JSON.
- **Test level:** unit

## Non-functional
- Stdlib plus the repo's own packages. No network in tests; the CLI uses `gh` for main checks even with `-issue-file`.
- The output holds spec text, the issue title and config, never environment values (S70-11).

## Open questions
None.
