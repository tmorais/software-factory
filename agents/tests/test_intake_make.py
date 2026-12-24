"""The real `make intake-*` targets must hand every `NAME=value` to the CLI as literal text (spec 278)."""

import os
import pathlib
import re
import shutil
import subprocess

import pytest

ROOT = pathlib.Path(__file__).resolve().parents[2]
TARGETS = ["intake-add", "intake-list", "intake-show", "intake-decide"]
VARIABLES = re.findall(r"export INTAKE_(\w+) =", (ROOT / "Makefile").read_text())

# Stands in for python3: records what the CLI would receive, then runs a nested make, which inherits MAKEFLAGS.
STUB = """#!/bin/sh
/usr/bin/env > "$SEEN"
printf 'nested:\\n\\t@true\\n' | make -f - nested
"""


def run_make(tmp_path, target, args=(), env=()):
    stub = tmp_path / "python3"
    stub.write_text(STUB)
    stub.chmod(0o755)
    seen = tmp_path / "seen"
    base = {
        "PATH": f"{tmp_path}{os.pathsep}{os.environ['PATH']}",
        "HOME": str(tmp_path),
        "SEEN": str(seen),
        **dict(env),
    }
    subprocess.run(
        [shutil.which("make"), "-C", str(ROOT), target, *args],
        env=base, check=True, capture_output=True, stdin=subprocess.DEVNULL, timeout=60,
    )
    return dict(line.split("=", 1) for line in seen.read_text().splitlines() if "=" in line)


def payload(tmp_path, name):
    return f"x$(shell touch {tmp_path}/ran-{name})$y"


def ran(tmp_path):
    return sorted(p.name for p in tmp_path.glob("ran-*"))


def test_every_variable_is_listed():
    assert {"FILE", "TARGET", "GROUP", "REF", "URL", "ID", "REV", "KEYCHAIN", "API"} <= set(VARIABLES)


@pytest.mark.parametrize("target", TARGETS)
# spec: S278-23
def test_command_line_values_are_literal_and_run_nothing(tmp_path, target):
    values = {name: payload(tmp_path, name) for name in VARIABLES}
    args = [f"{name}={value}" for name, value in values.items()]
    args.append(f"EXTRA={payload(tmp_path, 'EXTRA')}")  # an unknown NAME=value runs nothing either
    seen = run_make(tmp_path, target, args)
    assert ran(tmp_path) == []
    for name, value in values.items():
        assert seen[f"INTAKE_{name}"] == value
    assert "shell" not in seen.get("MAKEFLAGS", "")


# spec: S278-23
def test_environment_values_are_literal_and_run_nothing(tmp_path):
    values = {name: payload(tmp_path, name) for name in VARIABLES if name != "ID"}
    seen = run_make(tmp_path, "intake-add", env=values)
    assert ran(tmp_path) == []
    for name, value in values.items():
        assert seen[f"INTAKE_{name}"] == value


def test_id_is_taken_from_the_command_line_only(tmp_path):
    assert run_make(tmp_path, "intake-show", env={"ID": "from-env"}).get("INTAKE_ID", "") == ""
    assert run_make(tmp_path, "intake-show", ["ID=cand-1"])["INTAKE_ID"] == "cand-1"


# spec: S278-28
def test_approve_needs_an_explicit_target(tmp_path):
    f = tmp_path / "issue.md"
    f.write_text("Title\n\nBody\n")
    done = subprocess.run(
        ["make", "-C", str(ROOT), "intake-decide", "ID=cand-1", "REV=1", "ACTION=approve", "CLASS=bugfix",
         f"FILE={f}", "API=http://127.0.0.1:1"],
        capture_output=True, text=True, stdin=subprocess.DEVNULL, timeout=60,
    )
    assert done.returncode != 0
    assert "TARGET= is required" in done.stderr


def test_targets_stay_phony():
    text = (ROOT / "Makefile").read_text()
    phony = re.search(r"^\.PHONY:(.*)$", text, re.M).group(1).split()
    assert {"verify", "test-verify-image", "test-intake", "up-intake", *TARGETS} <= set(phony)


# spec: S278-23
def test_a_one_letter_name_runs_nothing(tmp_path):
    run_make(tmp_path, "intake-add", [f"v={payload(tmp_path, 'v')}"])
    assert ran(tmp_path) == []


def run_refused(tmp_path, args=(), env=()):
    return subprocess.run(
        ["make", "-C", str(ROOT), *args],
        env={"PATH": os.environ["PATH"], "HOME": str(tmp_path), **dict(env)},
        capture_output=True, text=True, stdin=subprocess.DEVNULL, timeout=60,
    )


# spec: S278-23
@pytest.mark.parametrize("target", TARGETS)
@pytest.mark.parametrize("where", ["command line", "environment"])
def test_a_user_set_goal_list_is_refused(tmp_path, target, where):
    goals = {"MAKECMDGOALS": "other"}
    args = [target, f"URL={payload(tmp_path, 'URL')}"]
    if where == "environment":
        done = run_refused(tmp_path, args, env=goals)
    else:
        done = run_refused(tmp_path, [*args, "MAKECMDGOALS=other"])
    assert done.returncode != 0
    assert "MAKECMDGOALS" in done.stderr
    assert ran(tmp_path) == []


# spec: S278-28
def test_an_exported_target_is_refused_for_a_decision(tmp_path):
    env = {"TARGET": "tmorais/factory-sandbox"}
    done = run_refused(tmp_path, ["intake-decide", "ID=cand-1", "REV=1", "ACTION=approve"], env=env)
    assert done.returncode != 0
    assert "TARGET is set in your environment" in done.stderr
    seen = run_make(tmp_path, "intake-decide", ["TARGET=o/r"], env=env)  # the command line wins
    assert seen["INTAKE_TARGET"] == "o/r"
