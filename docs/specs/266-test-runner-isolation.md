# Spec 266: run the installed test runner in isolation

| Field | Value |
|---|---|
| Issue | #266 |
| Pillar / ADR | P07 / ADR-0010 |
| Status | Implemented |

## Problem
The verification loop (P07) relies on the Python test command running the installed test runner. The command
should not depend on which files are in the tree, and a person should read changes to test tooling files.

## Scope
- **In:** `make test-agents` and `make verify` start pytest without the working directory on the import path;
  a `test-tooling` path rule in the rules risk scorer (ADR-0010 agents, `factoryd -risk=rules`).
- **Out:** changes to other risk rules or to the policy gate. `tmorais/factory-sandbox` gets its own PR.

## Contract
- Both targets run `python -P -m pytest`. `-P` needs Python 3.11 or later; the project requires 3.12.
- `pythonpath = ["src"]` in `agents/pyproject.toml` keeps working.
- Rule `test-tooling`: level high, no exempt work classes. It matches, on the new and the previous name:
  - `conftest.py`, `pytest.ini`, `.pytest.ini`, `pytest.toml`, `.pytest.toml`, `tox.ini`, `setup.cfg` in any directory;
  - a `pytest` or `_pytest` module (source or compiled) in any directory;
  - the `__init__` or `__main__` file of a `pytest` or `_pytest` package in any directory, and every file of
    such a package at the repository root.

## Scenarios

### S266-1: the targets run the runner in isolation
- **Given** the repository's `Makefile`
- **When** the recipe of `make test-agents` or `make verify` starts its interpreter
- **Then** the working directory is not on the import path
- **Test level:** unit

### S266-2: the same tests run
- **Given** the test suite before this change
- **When** `make test-agents` runs
- **Then** every test that ran before still runs
- **Test level:** unit

### S266-3: a test tooling change is high
- **Given** a diff that adds, changes, removes or renames a file the `test-tooling` rule matches
- **When** the rules scorer scores it
- **Then** the level is high and the reason names the rule
- **Test level:** unit

### S266-4: ordinary files keep their rating
- **Given** ordinary source and test files, files with similar names, or `pyproject.toml`
- **When** the rules scorer scores the diff
- **Then** the `test-tooling` rule does not fire
- **Test level:** unit

## Non-functional
`tox.ini` and `setup.cfg` can hold pytest configuration, so a change to either waits for a person in every work
class, dependency upgrades included.

## Open questions
None.
