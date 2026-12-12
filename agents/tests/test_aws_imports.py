"""Fitness function for ADR-0014: AWS SDKs are imported only in aws adapter modules.

Walks every module under agents/src with `ast` and fails on a forbidden import outside ALLOWED.
"""

from __future__ import annotations

import ast
from pathlib import Path

SRC = Path(__file__).resolve().parents[1] / "src"

# Import roots that reach AWS. strands.models.bedrock is how Strands reaches boto3.
FORBIDDEN = ("boto3", "botocore", "aioboto3", "bedrock_agentcore", "strands.models.bedrock")

# Paths relative to agents/src: the aws entrypoints.
ALLOWED = {
    "factory_agents/dependency_upgrader/app.py",  # AgentCore Runtime entrypoint (aws profile)
    "factory_agents/kit/models.py",  # explicit FACTORY_MODEL_PROVIDER=bedrock branch
}


def forbidden_imports(source: str) -> list[str]:
    hits: list[str] = []
    for node in ast.walk(ast.parse(source)):
        if isinstance(node, ast.Import):
            names = [a.name for a in node.names]
        elif isinstance(node, ast.ImportFrom) and node.level == 0 and node.module:
            names = [node.module, *(f"{node.module}.{a.name}" for a in node.names)]
        else:
            continue
        hits += [n for n in names if any(n == f or n.startswith(f + ".") for f in FORBIDDEN)]
    return hits


def test_aws_imports_only_in_aws_modules():
    offenders = {}
    for path in sorted(SRC.rglob("*.py")):
        rel = path.relative_to(SRC).as_posix()
        hits = forbidden_imports(path.read_text())
        if hits and rel not in ALLOWED:
            offenders[rel] = hits
    assert not offenders, f"AWS SDK imported outside aws adapter modules (ADR-0014): {offenders}"


def test_allowed_modules_exist():
    for rel in ALLOWED:
        assert (SRC / rel).is_file(), f"stale ALLOWED entry {rel}"


def test_detector_catches_forbidden_forms():
    for code in (
        "import boto3",
        "import botocore.session",
        "from boto3 import client",
        "from bedrock_agentcore.runtime import X",
        "from strands.models.bedrock import BedrockModel",
        "def f():\n    import boto3",
    ):
        assert forbidden_imports(code), code
    assert not forbidden_imports("import strands\nfrom strands.models.ollama import OllamaModel")
