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


def sandbox(tmp_path: Path, sub: str = "docs/proofs/pr-1") -> tuple[Path, Path]:
    """Copy the script into a temp repo layout, so the path guard accepts a proof dir without touching this repo."""
    script = tmp_path / "repo" / "scripts" / "sanitize_proof.py"
    script.parent.mkdir(parents=True)
    script.write_text(SANITIZE.read_text())
    proof = tmp_path / "repo" / sub
    proof.mkdir(parents=True)
    return script, proof


def chain(proof: Path, script: Path = SANITIZE) -> str:
    return f'python3 "{script}" "{proof}" && python3 "{script}" --check "{proof}" && echo COMMIT'


# spec: S59-3
def test_sanitize_gate_blocks_commit_when_residue_remains(tmp_path: Path) -> None:
    script, proof = sandbox(tmp_path)
    (proof / "unit.log").write_text("fine\nsee /Users/ for it\n")
    out = run(["bash", "-c", chain(proof, script)])
    assert out.returncode != 0
    assert "COMMIT" not in out.stdout
    assert "home-path" in out.stdout


# spec: S59-3
def test_sanitize_gate_blocks_commit_when_sanitize_step_skipped(tmp_path: Path) -> None:
    script, proof = sandbox(tmp_path)
    (proof / "pg.log").write_text("dsn postgres://factory:factory@127.0.0.1:5432/factory\n")
    out = run(["bash", "-c", f'python3 "{script}" --check "{proof}" && echo COMMIT'])
    assert out.returncode != 0
    assert "COMMIT" not in out.stdout


# spec: S59-3
def test_sanitize_gate_allows_commit_when_clean(tmp_path: Path) -> None:
    script, proof = sandbox(tmp_path)
    (proof / "pg.log").write_text("dsn postgres://factory:factory@127.0.0.1:5432/factory\n")
    out = run(["bash", "-c", chain(proof, script)])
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


CANARY = "mail me at someone@example.com\n"


def guard(script: Path, arg: str, home: Path, *flags: str) -> subprocess.CompletedProcess[str]:
    return run(["python3", str(script), *flags, arg], {"HOME": str(home)})


def canary_home(tmp_path: Path) -> tuple[Path, Path]:
    home = tmp_path / "home"
    home.mkdir()
    (home / "notes.txt").write_text(CANARY)
    return home, home / "notes.txt"


# spec: S107-1
@pytest.mark.parametrize("flags", [(), ("--check",)])
@pytest.mark.parametrize("arg", ["", "   "])
def test_empty_path_is_refused(tmp_path: Path, arg: str, flags: tuple[str, ...]) -> None:
    script, _ = sandbox(tmp_path)
    home, canary = canary_home(tmp_path)
    out = guard(script, arg, home, *flags)
    assert out.returncode == 2
    assert "empty path" in out.stderr
    assert canary.read_text() == CANARY


# spec: S107-2
@pytest.mark.parametrize("flags", [(), ("--check",)])
def test_root_and_home_are_refused(tmp_path: Path, flags: tuple[str, ...]) -> None:
    script, _ = sandbox(tmp_path)
    home, canary = canary_home(tmp_path)
    link = tmp_path / "link-to-home"
    link.symlink_to(home)
    for arg, word in [("/", "root"), (str(home), "home"), (str(home / "x" / ".."), "home"), (str(link), "home")]:
        out = guard(script, arg, home, *flags)
        assert out.returncode == 2, arg
        assert word in out.stderr, arg
    assert canary.read_text() == CANARY


# spec: S107-3
@pytest.mark.parametrize("flags", [(), ("--check",)])
def test_non_directories_and_outside_directories_are_refused(tmp_path: Path, flags: tuple[str, ...]) -> None:
    script, proof = sandbox(tmp_path)
    home, _ = canary_home(tmp_path)
    repo = tmp_path / "repo"
    outside = repo / "scripts" / "elsewhere"
    outside.mkdir()
    (outside / "a.log").write_text(CANARY)
    (proof / "f.log").write_text(CANARY)
    escape = repo / "docs" / "proofs" / "escape"
    escape.symlink_to(outside)
    dotdot = repo / "docs" / "proofs" / "pr-1" / ".." / ".." / ".."
    cases = {
        "file": str(proof / "f.log"),
        "missing": str(proof / "nope"),
        "outside": str(outside),
        **({} if flags else {"proofs root itself": str(repo / "docs" / "proofs")}),
        "symlink escape": str(escape),
        "dotdot escape": str(dotdot),
        "repo root": str(repo),
    }
    for name, arg in cases.items():
        out = guard(script, arg, home, *flags)
        assert out.returncode == 2, name
        assert "sanitize_proof:" in out.stderr, name
    assert (outside / "a.log").read_text() == CANARY
    assert (proof / "f.log").read_text() == CANARY


# spec: S107-4
@pytest.mark.parametrize("sub", ["docs/proofs/pr-1", ".proofs/pr-1-abc"])
def test_valid_proof_directories_still_work(tmp_path: Path, sub: str) -> None:
    script, proof = sandbox(tmp_path, sub)
    home, _ = canary_home(tmp_path)
    log = proof / "x.log"
    log.write_text(CANARY + "token=abcdef0123456789\n")
    assert guard(script, str(proof), home, "--check").returncode == 1
    assert log.read_text().startswith(CANARY)
    out = guard(script, str(proof), home)
    assert out.returncode == 0, out.stderr
    assert "someone@example.com" not in log.read_text()
    assert guard(script, str(proof), home, "--check").returncode == 0


# spec: S107-4
def test_symlinked_files_inside_a_proof_directory_are_not_rewritten(tmp_path: Path) -> None:
    script, proof = sandbox(tmp_path)
    home, canary = canary_home(tmp_path)
    (proof / "link.log").symlink_to(canary)
    out = guard(script, str(proof), home)
    assert out.returncode == 0, out.stderr
    assert canary.read_text() == CANARY


# spec: S107-5
def test_commit_chain_stops_on_an_empty_path_variable(tmp_path: Path) -> None:
    script, _ = sandbox(tmp_path)
    home, canary = canary_home(tmp_path)
    cmd = f'D=""; python3 "{script}" "$D" && python3 "{script}" --check "$D" && echo COMMIT'
    out = run(["bash", "-c", cmd], {"HOME": str(home)})
    assert out.returncode != 0
    assert "COMMIT" not in out.stdout
    assert canary.read_text() == CANARY


# spec: S107-6
def test_check_accepts_the_proof_roots_but_in_place_does_not(tmp_path: Path) -> None:
    script, proof = sandbox(tmp_path)
    home, _ = canary_home(tmp_path)
    root = proof.parent
    other = tmp_path / "repo" / ".proofs"
    other.mkdir()
    assert guard(script, str(root), home, "--check").returncode == 0
    assert guard(script, str(other), home, "--check").returncode == 0
    (proof / "x.log").write_text(CANARY)
    check = guard(script, str(root), home, "--check")
    assert check.returncode == 1
    assert (proof / "x.log").read_text() == CANARY
    for d in (root, other):
        out = guard(script, str(d), home)
        assert out.returncode == 2
    assert (proof / "x.log").read_text() == CANARY
