# Spec 269: a real merge needs a real risk score and real checks

| Field | Value |
|---|---|
| Issue | #269 |
| Pillar / ADR | P07 / ADR-0014 |
| Status | Implemented |

## Problem
`factoryd` picks each adapter with its own flag, real or fake (ADR-0014). Landing (P07) rests on the risk score and on
the checks of the head being merged, so the real merge adapter has to run with the real adapters for both.

## Scope
- **In:** a startup check on the adapter flags of `factoryd`.
- **Out:** any change to the kill switch, policies, budgets, charter or the workflow. Fake merge setups are unchanged.

## Contract
- `-lander=github` (`FACTORY_LANDER=github`) requires `-risk=rules` (`FACTORY_RISK=rules`) and `-ci=container`
  (`FACTORY_CI=container`). Otherwise `factoryd` exits non-zero at startup, before it contacts any dependency, with one
  message naming every missing setting. It applies to the API and worker roles alike.
- Both policy gates are accepted: `legacy` is the in-code green-lane rule and `cedar` evaluates `policies/`.
- `-policy=cedar` without `-risk=rules` still starts with a warning when the merge is fake.
- The existing agent and GitHub credential requirements of each adapter are unchanged.

## Scenarios

### S269-1: the real merge needs the rules risk scorer
- **Given** `-lander=github` and `-ci=container`
- **When** `-risk` is not `rules`
- **Then** startup fails and the message names `-risk=rules` and `FACTORY_RISK=rules`
- **Test level:** unit

### S269-2: the real merge needs container CI
- **Given** `-lander=github` and `-risk=rules`
- **When** `-ci` is not `container`
- **Then** startup fails and the message names `-ci=container` and `FACTORY_CI=container`
- **Test level:** unit

### S269-3: the complete real set is accepted
- **Given** `-lander=github`, `-risk=rules`, `-ci=container`
- **When** `factoryd` starts with `-agent=http` or `hybrid` and either policy gate
- **Then** the adapter check passes
- **Test level:** unit

### S269-4: refusal comes first
- **Given** an incomplete real merge set, by flag or by environment variable
- **When** the `factoryd` process starts
- **Then** it exits non-zero with the message, without needing Temporal, flagd or Postgres
- **Test level:** integration (subprocess)

### S269-5: fake merge setups still start
- **Given** `-lander=fake`
- **When** any combination of `-ci`, `-risk` and `-policy` is set
- **Then** the adapter check passes
- **Test level:** unit

### S269-6: documented profiles still start
- **Given** the profiles in the Compose file, the env example, the README, the local profile doc and the console demo
- **When** their adapter settings are checked
- **Then** every one passes
- **Test level:** unit (reads the files)

## Non-functional
No I/O, no new dependency, no new flag. The message holds setting names only, no values or credentials.

## Open questions
None.
