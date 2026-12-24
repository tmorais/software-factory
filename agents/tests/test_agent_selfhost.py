"""Spec 230: the agent-selfhost image definition. No Docker, no network, no model calls.

The image behaviour itself is `make test-verify-agent-image`; the compose selection is `deploy/local/self_profile_test.go`.
"""
import os
import re
import subprocess
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[2]
DOCKERFILE = ROOT / "deploy" / "docker" / "agent.Dockerfile"
FAKES = Path(__file__).parent / "fixtures" / "image-test"  # checked in: the image test's /tmp is noexec


def stage(name: str) -> tuple[str, list[str]]:
    """The base and the instruction lines of one build stage."""
    text = DOCKERFILE.read_text()
    m = re.search(rf"^FROM (\S+) AS {name}\n(.*?)(?=^FROM |\Z)", text, flags=re.M | re.S)
    assert m, f"no stage {name}"
    return m[1], [line for line in m[2].splitlines() if line and not line.startswith("#")]


def test_selfhost_agent_shares_the_ci_toolchain_and_adds_only_the_entrypoint():  # spec: S230-1
    base, lines = stage("agent-selfhost")
    assert base == "ci-runner-selfhost"
    entrypoint = [line for line in stage("agent")[1] if line.startswith("ENTRYPOINT")]
    assert lines == entrypoint


def test_default_agent_stage_takes_no_toolchain():  # spec: S230-4
    base, lines = stage("agent")
    assert base == "toolchain"
    assert not any(line.startswith(("COPY", "ENV")) or "pytest" in line for line in lines)


def image_test(fault: str) -> tuple[int, str]:
    """Run the image test against the stand-in docker. Exit 99 means it got past the package comparison."""
    env = os.environ | {"PATH": f"{FAKES}{os.pathsep}{os.environ['PATH']}", "FAULT": fault,
                        "IMAGE": "fake/image", "BASE_IMAGE": "fake/base"}
    done = subprocess.run(["bash", str(ROOT / "scripts" / "test-verify-agent-image.sh")],
                          env=env, capture_output=True, text=True, timeout=60)
    return done.returncode, done.stdout


@pytest.mark.parametrize("image", ["base", "image"])
@pytest.mark.parametrize("fault, message", [
    ("inspect fail", "cannot inspect"),
    *((f, "cannot list the packages of") for f in (
        "run fail", "run empty", "pip fail", "pip empty", "dpkg fail", "dpkg empty")),
])
def test_image_test_fails_when_an_image_cannot_be_read(image, fault, message):  # spec: S230-7
    code, out = image_test(f"{image} {fault}")
    assert code == 1, out
    assert f"FAIL: {message} fake/{image}" in out


def test_image_test_compares_the_two_package_lists():  # spec: S230-3
    code, out = image_test("")
    assert code == 99, out
    code, out = image_test("base extra package")
    assert code == 1, out
    assert "FAIL: packages of the default agent missing: only-in-base" in out
