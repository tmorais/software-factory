"""Tests for scripts/sanitize_proof.py (spec: docs/specs/48-spec-driven-and-proofs.md).

Secrets are assembled from parts so this file itself never contains a scannable token.
"""

from __future__ import annotations

import importlib.util
import sys
from pathlib import Path

import pytest

_SCRIPT = Path(__file__).resolve().parents[2] / "scripts" / "sanitize_proof.py"
_spec = importlib.util.spec_from_file_location("sanitize_proof", _SCRIPT)
assert _spec and _spec.loader
sp = importlib.util.module_from_spec(_spec)
sys.modules["sanitize_proof"] = sp
_spec.loader.exec_module(sp)

GH = "gh" + "p_" + "a1B2c3D4e5F6g7H8i9J0k1L2m3N4o5P6q7R8"
PAT = "github" + "_pat_" + "11ABCDEFG0abcdefghij_KLMNOPQRSTUVWXYZ0123456789"
ANT = "sk" + "-ant-" + "api03-AbCdEf123456_xyz"
SK = "sk" + "-" + "ABCDEFGHIJKLMNOPQRSTUVWX1234"
AWS = "AK" + "IA" + "ABCDEFGHIJKLMNOP"
PEM = "-----BEGIN " + "RSA PRIVATE KEY-----\nMIIEabc\ndef==\n-----END " + "RSA PRIVATE KEY-----"
HOST = "buildbox-17"


def write(tmp_path: Path, text: str, name: str = "unit.log") -> Path:
    p = tmp_path / name
    p.write_text(text, encoding="utf-8")
    return p


@pytest.fixture(autouse=True)
def _allow_tmp_dirs(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    """The path guard (spec 107) only accepts dirs under the repo's proof roots; treat tmp_path's parent as that root.

    The guard itself is tested in test_reviewer_parallel_safety.py against a copy of the script in a temp repo layout.
    """
    monkeypatch.setattr(sp, "REPO_ROOT", tmp_path.parent)
    monkeypatch.setattr(sp, "ALLOWED_PARENTS", (".",))


def run(tmp_path: Path, *extra: str) -> int:
    return sp.main([*extra, "--host", HOST, str(tmp_path)])


def sanitized(tmp_path: Path, text: str) -> str:
    p = write(tmp_path, text)
    assert run(tmp_path) == 0
    return p.read_text(encoding="utf-8")


# spec: S48-1
def test_tokens_keys_and_pem_are_redacted(tmp_path: Path) -> None:
    out = sanitized(tmp_path, f"a {GH}\nb {PAT}\nc {ANT}\nd {SK}\ne {AWS}\n{PEM}\nend\n")
    assert out == "a [REDACTED]\nb [REDACTED]\nc [REDACTED]\nd [REDACTED]\ne [REDACTED]\n[REDACTED]\nend\n"


# spec: S48-2
def test_auth_headers_keep_scheme_and_redact_value(tmp_path: Path) -> None:
    out = sanitized(tmp_path, "Authorization: Bearer abc123def456ghi\nsent Bearer zzzzzzzzzz9999 ok\nAuthorization: Basic dXNlcjpwdw==\n")
    assert out == "Authorization: Bearer [REDACTED]\nsent Bearer [REDACTED] ok\nAuthorization: Basic [REDACTED]\n"


# spec: S48-3
@pytest.mark.parametrize(
    ("raw", "want"),
    [
        ("PASSWORD=hunter2", "PASSWORD=[REDACTED]"),
        ("GITHUB_TOKEN: abcdef", "GITHUB_TOKEN: [REDACTED]"),
        ('{"api_key": "k-123", "n": 1}', '{"api_key": "[REDACTED]", "n": 1}'),
        ("client_secret = s3cr3t", "client_secret = [REDACTED]"),
        ("passwd=x", "passwd=[REDACTED]"),
        ("max_tokens=512 tokens: 7", "max_tokens=512 tokens: 7"),
    ],
)
def test_secret_assignments(tmp_path: Path, raw: str, want: str) -> None:
    assert sanitized(tmp_path, raw + "\n") == want + "\n"


# spec: S48-4
def test_dsn_credentials(tmp_path: Path) -> None:
    out = sanitized(tmp_path, "dsn postgres://factory:factory@127.0.0.1:5432/factory?sslmode=disable\nhttps://github.com/a/b\n")
    assert out == "dsn postgres://[REDACTED]@127.0.0.1:5432/factory?sslmode=disable\nhttps://github.com/a/b\n"


# spec: S48-5
def test_home_paths(tmp_path: Path) -> None:
    out = sanitized(tmp_path, "/Users/alice/src/x.go:3\nin /home/bob/.cache\n")
    assert out == "~/src/x.go:3\nin ~/.cache\n"


# spec: S48-6
def test_emails(tmp_path: Path) -> None:
    out = sanitized(
        tmp_path,
        "by jane.doe+ci@example.com\nCo-Authored-By: Claude <noreply@anthropic.com>\nnoreply@github.com\n",
    )
    assert out == "by [email]\nCo-Authored-By: Claude <noreply@anthropic.com>\nnoreply@github.com\n"


# spec: S48-7
def test_hostname(tmp_path: Path) -> None:
    out = sanitized(tmp_path, f"ran on {HOST} and {HOST.upper()}, not {HOST}-2 or x{HOST}\n")
    assert out == f"ran on [host] and [host], not {HOST}-2 or x{HOST}\n"


# spec: S48-8
def test_env_dump_removed_single_assignment_kept(tmp_path: Path) -> None:
    dump = "HOME=/root\nPATH=/usr/bin\nLANG=C\nSHELL=/bin/sh\n"
    out = sanitized(tmp_path, f"before\n{dump}after\nGOFLAGS=-count=1\n")
    assert out == "before\n[env dump removed]\nafter\nGOFLAGS=-count=1\n"


# spec: S48-9
def test_clean_pass_leaves_files_untouched(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    text = "ok  \tgithub.com/x/y\t0.4s\n--- PASS: TestThing (0.00s)\n"
    p = write(tmp_path, text)
    sub = tmp_path / "nested"
    sub.mkdir()
    q = write(sub, "42 passed\n", "unit-py.log")
    before = (p.read_bytes(), q.read_bytes())
    assert run(tmp_path) == 0
    assert (p.read_bytes(), q.read_bytes()) == before
    assert "clean" in capsys.readouterr().out


# spec: S48-10
def test_residue_fails_with_file_and_line_and_no_secret(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    p = write(tmp_path, "fine\nlook in /Users/ for it\nok\n-----BEGIN " + "PRIVATE KEY-----\nMIIEsecretbody\n")
    assert run(tmp_path) == 1
    out = capsys.readouterr().out
    assert f"{p}:2: home-path" in out
    assert f"{p}:4: private-key" in out
    assert "MIIEsecretbody" not in out


# spec: S48-11
def test_idempotent(tmp_path: Path) -> None:
    text = (
        f"{GH} {ANT} {AWS}\n{PEM}\nAuthorization: Bearer abc123def456ghi\nPASSWORD=x token: y\n"
        f"postgres://u:p@h:1/d\n/Users/al/x\nme@example.com noreply@github.com {HOST}\n"
        "HOME=/r\nPATH=/b\nLANG=C\nGOFLAGS=-count=1\n"
    )
    p = write(tmp_path, text)
    assert run(tmp_path) == 0
    once = p.read_bytes()
    assert once != text.encode()
    assert run(tmp_path) == 0
    assert p.read_bytes() == once
    assert run(tmp_path, "--check") == 0


# spec: S48-12
def test_check_mode_never_writes(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    p = write(tmp_path, f"token={GH}\n")
    before = p.read_bytes()
    assert run(tmp_path, "--check") == 1
    assert f"{p}:1:" in capsys.readouterr().out
    assert p.read_bytes() == before
    assert sp.main([str(tmp_path / "missing")]) == 2
