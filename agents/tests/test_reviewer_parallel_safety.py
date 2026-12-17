"""Tests for the reviewer's parallel-safety tooling (spec: docs/specs/59-reviewer-parallel-safety.md).

Docker is faked with a shell script that logs every call; no real container is touched.
"""

from __future__ import annotations

import os
import stat
import subprocess
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[2]
PG = ROOT / "scripts" / "reviewer-pg.sh"
SANITIZE = ROOT / "scripts" / "sanitize_proof.py"


def run(cmd: list[str], env: dict[str, str] | None = None) -> subprocess.CompletedProcess[str]:
    return subprocess.run(cmd, capture_output=True, text=True, env={**os.environ, **(env or {})}, cwd=ROOT, check=False)


def fake_docker(tmp_path: Path) -> tuple[Path, Path]:
    log = tmp_path / "docker.log"
    exe = tmp_path / "docker"
    exe.write_text(
        "#!/usr/bin/env bash\n"
        f'echo "$@" >> "{log}"\n'
        'if [ "$1" = ps ] && [ "$2" = -a ]; then printf "%s" "$FAKE_PS_NAMES"; fi\n'
        'if [ "$1" = ps ] && [ "$2" = --format ]; then printf "%s" "$FAKE_PS_PORTS"; fi\n'
        "exit 0\n"
    )
    exe.chmod(exe.stat().st_mode | stat.S_IEXEC)
    return exe, log


# spec: S59-1
@pytest.mark.parametrize(("pr", "port"), [(59, "55059"), (7, "55007"), (1000, "55000"), (1234, "55234"), (999, "55999")])
def test_port_is_derived_from_pr_number(pr: int, port: str) -> None:
    out = run(["bash", str(PG), "port", str(pr)])
    assert out.returncode == 0
    assert out.stdout.strip() == port


# spec: S59-2
def test_busy_port_fails_clearly_and_touches_no_container(tmp_path: Path) -> None:
    exe, log = fake_docker(tmp_path)
    env = {"DOCKER": str(exe), "FAKE_PS_NAMES": "", "FAKE_PS_PORTS": "127.0.0.1:55059->5432/tcp\n"}
    out = run(["bash", str(PG), "start", "59"], env)
    assert out.returncode == 3
    assert "55059 is busy" in out.stderr
    assert "not stopping anything" in out.stderr
    calls = log.read_text()
    for forbidden in ("stop", "rm ", "kill", "run "):
        assert forbidden not in calls


# spec: S59-2
def test_existing_container_name_is_never_replaced(tmp_path: Path) -> None:
    exe, log = fake_docker(tmp_path)
    out = run(["bash", str(PG), "start", "59"], {"DOCKER": str(exe), "FAKE_PS_NAMES": "rv-pg-59\n", "FAKE_PS_PORTS": ""})
    assert out.returncode == 3
    assert "already exists" in out.stderr
    assert "run " not in log.read_text()


# spec: S59-2
def test_stop_only_targets_label_and_name_it_started(tmp_path: Path) -> None:
    exe, log = fake_docker(tmp_path)
    run(["bash", str(PG), "stop", "59"], {"DOCKER": str(exe)})
    calls = log.read_text()
    assert "label=sf.reviewer-pg=59" in calls
    assert "name=^rv-pg-59$" in calls


def chain(proof: Path) -> str:
    return f'python3 "{SANITIZE}" "{proof}" && python3 "{SANITIZE}" --check "{proof}" && echo COMMIT'


# spec: S59-3
def test_sanitize_gate_blocks_commit_when_residue_remains(tmp_path: Path) -> None:
    proof = tmp_path / "proof"
    proof.mkdir()
    (proof / "unit.log").write_text("fine\nsee /Users/ for it\n")
    out = run(["bash", "-c", chain(proof)])
    assert out.returncode != 0
    assert "COMMIT" not in out.stdout
    assert "home-path" in out.stdout


# spec: S59-3
def test_sanitize_gate_blocks_commit_when_sanitize_step_skipped(tmp_path: Path) -> None:
    proof = tmp_path / "proof"
    proof.mkdir()
    (proof / "pg.log").write_text("dsn postgres://factory:factory@127.0.0.1:5432/factory\n")
    out = run(["bash", "-c", f'python3 "{SANITIZE}" --check "{proof}" && echo COMMIT'])
    assert out.returncode != 0
    assert "COMMIT" not in out.stdout


# spec: S59-3
def test_sanitize_gate_allows_commit_when_clean(tmp_path: Path) -> None:
    proof = tmp_path / "proof"
    proof.mkdir()
    (proof / "pg.log").write_text("dsn postgres://factory:factory@127.0.0.1:5432/factory\n")
    out = run(["bash", "-c", chain(proof)])
    assert out.returncode == 0
    assert "COMMIT" in out.stdout
    assert "factory:factory" not in (proof / "pg.log").read_text()


# spec: S59-4
def test_make_test_pg_never_prints_the_dsn(tmp_path: Path) -> None:
    gobin = tmp_path / "bin"
    gobin.mkdir()
    fake_go = gobin / "go"
    fake_go.write_text('#!/usr/bin/env bash\necho "go $1 ok"\n')
    fake_go.chmod(fake_go.stat().st_mode | stat.S_IEXEC)
    dsn = "postgres://factory:S3cretPw@127.0.0.1:55059/factory?sslmode=disable"
    out = run(["make", "test-pg", f"PG_DSN={dsn}"], {"PATH": f"{gobin}{os.pathsep}{os.environ['PATH']}"})
    text = out.stdout + out.stderr
    assert out.returncode == 0
    assert "S3cretPw" not in text
    assert "postgres://" not in text
    assert "127.0.0.1:55059" in text
