"""Spec 230: the agent-selfhost image definition. No Docker, no network, no model calls.

The image behaviour itself is `make test-verify-agent-image`; the compose selection is `deploy/local/self_profile_test.go`.
"""
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
DOCKERFILE = ROOT / "deploy" / "docker" / "agent.Dockerfile"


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
