"""Tests for scripts/factory_proof.py (spec: docs/specs/155-proof-bundle.md, parent docs/specs/112-factory-proof.md).

Synthetic bytes only, in a temporary trusted repo root. Secrets are assembled from parts so this file never contains
a scannable token.
"""

from __future__ import annotations

import hashlib
import importlib.util
import json
import os
import sys
from pathlib import Path

import pytest

_SCRIPT = Path(__file__).resolve().parents[2] / "scripts" / "factory_proof.py"
_spec = importlib.util.spec_from_file_location("factory_proof", _SCRIPT)
assert _spec and _spec.loader
fp = importlib.util.module_from_spec(_spec)
sys.modules["factory_proof"] = fp
_spec.loader.exec_module(fp)

HEAD = "a" * 40
PR = 7
CANARY = "gh" + "p_" + "a1B2c3D4e5F6g7H8i9J0k1L2m3N4o5P6q7R8"
RAW_PROOF = f"# Proof\nverdict: ok\ntoken {CANARY}\n"
CLEAN_PROOF = "# Proof\nverdict: ok\ntoken [REDACTED]\n"


@pytest.fixture
def repo(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Path:
    root = tmp_path / "repo"
    root.mkdir()
    monkeypatch.setattr(fp.sp, "REPO_ROOT", root)
    return root


def bundle_dir(repo: Path, head: str = HEAD) -> Path:
    d = repo / ".proofs" / f"pr-{PR}" / head
    d.mkdir(parents=True, exist_ok=True)
    return d


def seed(repo: Path, proof: str = RAW_PROOF) -> Path:
    d = bundle_dir(repo)
    (d / "PROOF.md").write_text(proof, encoding="utf-8")
    (d / "unit-go.log").write_text("ok  \tgithub.com/x/y\t0.4s\n", encoding="utf-8")
    return d


def sha(text: str) -> str:
    return hashlib.sha256(text.encode()).hexdigest()


# spec: S155-1
# spec: S112-1
def test_stage_proof(repo: Path) -> None:
    d = seed(repo)
    b = fp.stage_proof(PR, HEAD)
    got = (d / "PROOF.md").read_bytes()
    assert got == CLEAN_PROOF.encode()  # canary removed, trailing newline kept
    assert CANARY.encode() not in got
    assert b.digest == sha(CLEAN_PROOF) and len(b.digest) == 64 and b.digest == b.digest.lower()
    assert b.head == HEAD and b.path == d
    assert b.files == {"PROOF.md": sha(CLEAN_PROOF), "unit-go.log": sha("ok  \tgithub.com/x/y\t0.4s\n")}
    assert all(not os.access(d / n, os.W_OK) for n in b.files)  # frozen
    assert fp.stage_proof(PR, HEAD).digest == b.digest  # restaging frozen bytes is stable


def _never_hash(*_a: object, **_k: object) -> str:
    raise AssertionError("hashed unsafe evidence")


# spec: S155-2
# spec: S112-2
@pytest.mark.parametrize(
    "case",
    ["bad-head", "bad-pr", "symlink-file", "symlink-dir", "no-summary", "empty-summary", "binary", "bad-utf8",
     "sanitizer-error", "check-error", "residue", "no-dir", "git-entry", "hardlink", "unreadable-dir"],
)
# spec: S49-18
# spec: S114-18
def test_unsafe_proof(
    repo: Path, monkeypatch: pytest.MonkeyPatch, request: pytest.FixtureRequest, case: str
) -> None:
    monkeypatch.setattr(fp, "sha256_hex", _never_hash)
    pr, head = PR, HEAD
    if case == "bad-head":
        head = "../" + "b" * 37
    elif case == "bad-pr":
        pr = 0
    elif case == "no-dir":
        pass
    elif case == "symlink-dir":
        outside = repo.parent / "outside"
        outside.mkdir()
        (outside / "PROOF.md").write_text("x\n")
        (repo / ".proofs" / f"pr-{PR}").mkdir(parents=True)
        (repo / ".proofs" / f"pr-{PR}" / HEAD).symlink_to(outside, target_is_directory=True)
    else:
        d = seed(repo)
        if case == "symlink-file":
            outside = repo.parent / "secret.txt"
            outside.write_text("top secret\n")
            (d / "link.log").symlink_to(outside)
        elif case == "no-summary":
            (d / "PROOF.md").unlink()
        elif case == "empty-summary":
            (d / "PROOF.md").write_bytes(b"")
        elif case == "binary":
            (d / "blob.bin").write_bytes(b"\x00\x01\x02")
        elif case == "git-entry":  # the sanitizer skips any .git path, so it would hash unsanitized bytes
            (d / ".git").mkdir()
            (d / ".git" / "log").write_text(f"token {CANARY}\n")
        elif case == "hardlink":
            outside = repo.parent / "outside.log"
            outside.write_text(f"token {CANARY}\n")
            outside.chmod(0o644)
            os.link(outside, d / "linked.log")
        elif case == "unreadable-dir":
            (d / "sub").mkdir()
            (d / "sub" / "x.log").write_text("x\n")
            (d / "sub").chmod(0)
            request.addfinalizer(lambda: (d / "sub").chmod(0o755))
        elif case == "bad-utf8":
            (d / "blob.log").write_bytes(b"\xff\xfe\xfa")
        elif case == "sanitizer-error":
            monkeypatch.setattr(fp.sp, "run", lambda *a, **k: (_ for _ in ()).throw(OSError("disk")))
        elif case == "check-error":
            real = fp.sp.run
            monkeypatch.setattr(fp.sp, "run", lambda root, *, check, extra_hosts: 2 if check else real(root, check=check, extra_hosts=extra_hosts))
        elif case == "residue":
            (d / "PROOF.md").write_text("# Proof\nsee /Users/ for it\n")
    with pytest.raises(fp.ProofError) as e:
        fp.stage_proof(pr, head)
    assert CANARY not in str(e.value) and "top secret" not in str(e.value)
    if case == "git-entry":
        assert ".git" in str(e.value)  # names the blocking file
    if case == "hardlink":
        out = repo.parent / "outside.log"
        assert out.read_text() == f"token {CANARY}\n" and out.stat().st_mode & 0o777 == 0o644  # untouched
        assert "linked.log" in str(e.value)
    if case == "symlink-file":
        assert (repo.parent / "secret.txt").read_text() == "top secret\n"  # never followed or rewritten
    if case == "symlink-dir":
        assert (repo.parent / "outside" / "PROOF.md").read_text() == "x\n"


# spec: S182-1
# spec: S155-2
# spec: S112-2
def test_unreadable_log(repo: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    log = seed(repo) / "unit-go.log"
    log.chmod(0)
    if os.access(log, os.R_OK):  # privileged runners can bypass mode 000
        read = Path.read_bytes

        def denied(path: Path) -> bytes:
            if path == log:
                raise PermissionError(CANARY)
            return read(path)

        monkeypatch.setattr(Path, "read_bytes", denied)
    monkeypatch.setattr(fp, "sha256_hex", _never_hash)
    with pytest.raises(fp.ProofError) as error:
        fp.stage_proof(PR, HEAD)
    assert CANARY not in str(error.value) and str(log) not in str(error.value)


# spec: S182-2
# spec: S155-4
# spec: S112-8
def test_verify_read_error(repo: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    bundle, blob = staged(repo)

    def denied(_path: Path) -> bytes:
        raise OSError(CANARY)

    monkeypatch.setattr(Path, "read_bytes", denied)
    with pytest.raises(fp.ProofError) as error:
        fp.verify_publication(bundle, blob, HEAD)
    assert CANARY not in str(error.value)


def staged(repo: Path) -> tuple[object, bytes]:
    seed(repo)
    b = fp.stage_proof(PR, HEAD)
    return b, CLEAN_PROOF.encode()


# spec: S155-3
# spec: S155-4
# spec: S155-5
# spec: S112-8
# spec: S49-18
# spec: S114-18
def test_publish_proof(repo: Path) -> None:
    b, blob = staged(repo)
    # happy path and duplicate retry are idempotent, staged bytes unchanged
    assert fp.verify_publication(b, blob, HEAD) == b.digest
    assert fp.verify_publication(b, blob, HEAD) == b.digest
    assert (b.path / "PROOF.md").read_bytes() == blob

    # pending merge (no blob), interrupted (truncated), tampered, moved head: refused; retry after completion works
    for bad_blob, head in [
        (None, HEAD),
        (b"", HEAD),
        (blob[:-1], HEAD),  # missing trailing newline
        (blob + b"\n", HEAD),
        (blob.replace(b"ok", b"no"), HEAD),
        (blob, "c" * 40),
        (blob, "not-a-sha"),
    ]:
        with pytest.raises(fp.ProofError):
            fp.verify_publication(b, bad_blob, head)
    assert fp.verify_publication(b, blob, HEAD) == b.digest

    # staged bytes changed after freezing
    p = b.path / "PROOF.md"
    p.chmod(0o644)
    p.write_bytes(blob + b"extra\n")
    with pytest.raises(fp.ProofError):
        fp.verify_publication(b, blob + b"extra\n", HEAD)
    p.write_bytes(blob)
    p.chmod(0o444)
    (b.path / "extra.log").write_text("new file\n")  # file added after freezing
    with pytest.raises(fp.ProofError):
        fp.verify_publication(b, blob, HEAD)


# spec: S155-1
# spec: S155-3
# spec: S155-4
# spec: S183-1
def test_cli(repo: Path, capsys: pytest.CaptureFixture[str], tmp_path: Path) -> None:
    d = seed(repo)
    man = tmp_path / "manifest.json"
    assert fp.main(["stage", "--pr", str(PR), "--head", HEAD, "--manifest", str(man)]) == 0
    assert capsys.readouterr().out.strip().splitlines()[-1] == sha(CLEAN_PROOF)  # digest is the last line
    assert fp.main(["stage", "--pr", str(PR), "--head", HEAD, "--manifest", str(man)]) == 1  # never overwrite
    assert fp.main(["stage", "--pr", "0", "--head", HEAD, "--manifest", str(tmp_path / "m2.json")]) == 1
    assert fp.main(["stage", "--pr", str(PR), "--head", HEAD, "--manifest", str(d / "m.json")]) == 1  # inside bundle
    blob = tmp_path / "published.md"
    blob.write_text(CLEAN_PROOF)

    def verify(digest: str = sha(CLEAN_PROOF), head: str = HEAD, manifest: Path = man) -> int:
        return fp.main(["verify", "--pr", str(PR), "--head", HEAD, "--digest", digest, "--manifest", str(manifest),
                        "--blob", str(blob), "--current-head", head])

    assert verify() == 0
    assert verify(head="d" * 40) == 1
    assert verify(digest="0" * 64) == 1
    assert verify(manifest=tmp_path / "missing.json") == 1
    malformed = tmp_path / "malformed.json"
    ids = {"pr": PR, "head": HEAD}
    capsys.readouterr()
    for value in ([], None, "private", 42, False, ids, {**ids, "files": ["private"]}, {**ids, "files": None}):
        malformed.write_text(json.dumps(value))
        assert verify(manifest=malformed) == 1
        captured = capsys.readouterr()
        assert captured.out == ""
        assert captured.err == "factory_proof: manifest missing or unreadable\n"

    log = d / "unit-go.log"
    log.chmod(0o644)
    log.write_text("replaced\n")  # log replaced, summary, digest and head unchanged
    assert verify() == 1
    log.write_text("ok  \tgithub.com/x/y\t0.4s\n")
    assert verify() == 0
    (d / "added.log").write_text("new\n")
    assert verify() == 1
    (d / "added.log").unlink()
    log.unlink()
    assert verify() == 1
