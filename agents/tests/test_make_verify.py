"""Spec 62: `make verify` and the ci-runner-selfhost image definition. No Docker, no network, no model calls.

The image behaviour itself (no network, no .git, read-only rootfs, twice) is `make test-verify-image`.
"""
import re
import shlex
import shutil
import subprocess
import sys
from pathlib import Path

import pytest

from factory_agents.ci import handler

ROOT = Path(__file__).resolve().parents[2]
DOCKERFILE = ROOT / "deploy" / "docker" / "agent.Dockerfile"

needs_make = pytest.mark.skipif(shutil.which("make") is None, reason="make not installed")


def verify_recipe() -> list[str]:
    """Every command `make -n verify` would run, including the lint prerequisite."""
    out = subprocess.run(["make", "-n", "verify"], cwd=ROOT, capture_output=True, text=True, check=True).stdout
    return [line for line in out.splitlines() if line.strip()]


@needs_make
def test_verify_runs_lint_go_and_python_unit_and_stops_on_failure():  # spec: S62-1
    cmds = verify_recipe()
    joined = "\n".join(cmds)
    assert "gofmt -l" in joined and "go vet ./..." in joined
    assert "go test -count=1 ./..." in joined
    assert "pytest" in joined
    # lint first, then Go, then Python
    assert joined.index("go vet") < joined.index("go test") < joined.index("pytest")
    # A failing command must stop make: no ignored-error prefix or swallowed exit status.
    assert not any(c.lstrip().startswith("-") or "|| true" in c for c in cmds)


@needs_make
@pytest.mark.parametrize("target", ["test-agents", "verify"])
def test_make_starts_pytest_in_isolation_from_the_working_directory(target):  # spec: S266-1
    out = subprocess.run(["make", "-n", target], cwd=ROOT, capture_output=True, text=True, check=True).stdout
    runs = [line for line in out.splitlines() if "pytest" in line]
    assert len(runs) == 1, runs
    cmd = shlex.split(runs[0].split("&&")[-1])
    interpreter = cmd[: cmd.index("-m")]
    assert cmd[len(interpreter) :][:2] == ["-m", "pytest"], cmd
    # Start the recipe's interpreter with the recipe's flags, from the recipe's directory.
    probe = "import os, sys; print('' in sys.path or os.getcwd() in sys.path)"
    seen = subprocess.run([*interpreter, "-c", probe], cwd=ROOT / "agents", capture_output=True, text=True, check=True)
    assert seen.stdout.strip() == "False", interpreter


@needs_make
def test_isolation_keeps_every_test_collected():  # spec: S266-2
    def collected(*flags):
        cmd = [sys.executable, *flags, "-m", "pytest", "--collect-only", "-q", "-p", "no:cacheprovider"]
        out = subprocess.run(cmd, cwd=ROOT / "agents", capture_output=True, text=True, check=True).stdout
        return [line for line in out.splitlines() if "::" in line]

    assert collected("-P") == collected() != []


@needs_make
def test_verify_has_no_e2e_postgres_or_docker():  # spec: S62-4
    joined = "\n".join(verify_recipe())
    for banned in ("test-e2e", "test-pg", "test-integration", "docker", "-tags integration", "FACTORY_TEST_PG_DSN"):
        assert banned not in joined, banned
    # No `cd test/e2e` (the separate e2e module); the only mention allowed is lint's exclusion filter.
    assert "cd test/e2e" not in joined


def test_every_base_image_is_pinned_by_digest():  # spec: S62-6
    froms = re.findall(r"^FROM\s+(\S+)", DOCKERFILE.read_text(), flags=re.M)
    stages = {"toolchain", "ci-runner", "gotoolchain", "agent", "ci-runner-selfhost"}
    external = [f for f in froms if f not in stages]
    assert len(external) >= 2, froms
    for ref in external:
        assert re.search(r"@sha256:[0-9a-f]{64}$", ref), f"{ref} is not pinned by digest"


def test_selfhost_image_is_hermetic_and_non_root():  # spec: S62-6
    text = DOCKERFILE.read_text()
    stage = text[text.index("FROM ci-runner AS ci-runner-selfhost"):text.index("FROM toolchain AS agent")]
    for env in ("GOPROXY=off", "GOTOOLCHAIN=local", "GOMODCACHE=/opt/gomodcache"):
        assert env in stage
    assert "go mod download" in stage
    assert stage.rstrip().splitlines()[-1].strip() == "USER 10001:10001"
    # The pinned Go is at least what go.mod declares, and Python is the repo's >= 3.12.
    go_ref = re.search(r"FROM golang:(\d+\.\d+\.\d+)", text).group(1)
    want = re.search(r"^go (\d+\.\d+)", (ROOT / "go.mod").read_text(), flags=re.M).group(1)
    assert tuple(map(int, go_ref.split(".")[:2])) >= tuple(map(int, want.split(".")))
    assert re.search(r"FROM python:3\.1[2-9]\.\d+-slim", text)


def test_default_ci_runner_service_keeps_tmp_noexec():  # spec: S62-6
    compose = (ROOT / "deploy" / "local" / "docker-compose.yml").read_text()
    svc = compose[compose.index("\n  ci-runner:"):compose.index("\nnetworks:")]
    tmpfs = re.search(r"^    tmpfs:\n((?:      - .*\n)+)", svc, flags=re.M).group(1)
    mounts = [re.sub(r"\s+#.*", "", line.strip()[2:]) for line in tmpfs.splitlines()]
    assert mounts == ["/tmp"], mounts  # Docker's tmpfs default is noexec; no options may relax it
    # The exec tmpfs exists only in the self-host overlay, and the image points GOTMPDIR at it.
    overlay = (ROOT / "deploy" / "local" / "docker-compose.selfhost.yml").read_text()
    overlay_mounts = [ln.strip() for ln in overlay.splitlines() if ln.strip().startswith("- ")]
    assert overlay_mounts == ["- /gotmp:exec,nosuid,nodev,size=1g"], overlay_mounts
    assert "GOTMPDIR=/gotmp" in DOCKERFILE.read_text()


def test_default_ci_runner_target_keeps_model_sdks_out():  # spec: S62-6
    text = DOCKERFILE.read_text()
    runner = text[text.index("FROM toolchain AS ci-runner"):text.index("FROM golang:")]
    assert "--no-deps" in runner and "[local]" not in runner


def test_verification_command_comes_from_the_work_order_not_the_tree(tmp_path, monkeypatch):  # spec: S62-7
    base = tmp_path / "ci"
    tree = base / "wo-1"
    tree.mkdir(parents=True)
    monkeypatch.setattr(handler, "CI_BASE", str(base))
    # The tree tries to supply its own command and its own `verify` target; neither is consulted.
    (tree / "Makefile").write_text("verify:\n\t@exit 0\n")
    (tree / "verification_command").write_text("true\n")
    r = handler.handle({"work_order_id": "wo-1", "head_sha": "abc",
                        "verification_command": "sh -c 'exit 5'", "dir": str(tree)})
    assert r["passed"] is False and r["exit_code"] == 5
