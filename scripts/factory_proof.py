#!/usr/bin/env python3
"""Stage and verify sanitized proof bytes for a factory PR (spec 155, parent spec 112, ADR-0025).

Usage:
    python3 scripts/factory_proof.py stage  --pr N --head SHA --manifest FILE [--host NAME]
    python3 scripts/factory_proof.py verify --pr N --head SHA --digest D --manifest FILE --blob FILE --current-head SHA

`stage` works on .proofs/pr-N/SHA/ of this (trusted) repo: it refuses unsafe evidence, sanitizes the directory in
place, re-checks it, freezes it and writes the hash of every file to a new manifest
FILE outside the bundle and prints the SHA256 of the exact sanitized PROOF.md bytes. `verify` confirms a
published blob is byte-identical to that frozen PROOF.md, matches digest D recorded with the approval and that the
factory PR head has not moved. Exit codes: 0 ok, 1 refused. No network. Messages never contain file contents.
Python 3.12, stdlib only.
"""

from __future__ import annotations

import argparse
import hashlib
import importlib.util
import json
import os
import re
import stat
import sys
from collections.abc import Iterator, Sequence
from contextlib import contextmanager
from dataclasses import dataclass
from pathlib import Path

SUMMARY = "PROOF.md"
HEAD_RE = re.compile(r"[0-9a-f]{40}")


def _load_sanitizer():  # type: ignore[no-untyped-def]
    mod = sys.modules.get("sanitize_proof")
    if mod is None:
        spec = importlib.util.spec_from_file_location("sanitize_proof", Path(__file__).with_name("sanitize_proof.py"))
        assert spec and spec.loader
        mod = importlib.util.module_from_spec(spec)
        sys.modules["sanitize_proof"] = mod
        spec.loader.exec_module(mod)
    return mod


sp = _load_sanitizer()


class ProofError(Exception):
    """Evidence or publication refused. The message names the rule, never the content."""


@dataclass(frozen=True)
class Bundle:
    path: Path
    pr: int
    head: str
    digest: str  # SHA256 of the exact sanitized PROOF.md bytes
    files: dict[str, str]  # relative path -> SHA256


def sha256_hex(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def _check_ids(pr: int, head: str) -> None:
    if isinstance(pr, bool) or not isinstance(pr, int) or pr < 1:
        raise ProofError("pr must be a positive integer")
    if not isinstance(head, str) or not HEAD_RE.fullmatch(head):
        raise ProofError("head must be 40 lowercase hex characters")


def _bundle_dir(pr: int, head: str) -> Path:
    return Path(sp.REPO_ROOT) / ".proofs" / f"pr-{pr}" / head


@contextmanager
def _proof_io() -> Iterator[None]:
    try:
        yield
    except OSError as e:
        raise ProofError(f"proof filesystem error: {type(e).__name__}") from None


def _walk_error(error: OSError) -> None:
    raise error  # os.walk otherwise silently omits unreadable directories


def _inspect(d: Path) -> list[Path]:
    """Refuse symlinks, non-regular files, unreadable text and a missing summary. Returns the regular files."""
    base = Path(sp.REPO_ROOT) / ".proofs"
    probe = d
    while probe != base.parent:
        if probe.is_symlink():
            raise ProofError(f"symlink in proof path: {probe.name}")
        probe = probe.parent
    if not d.is_dir():
        raise ProofError("proof directory not found")
    why = sp.refusal(str(d))
    if why:
        raise ProofError(f"path refused by sanitize_proof: {why}")
    files: list[Path] = []
    for dirpath, dirnames, filenames in os.walk(d, onerror=_walk_error):
        dirnames.sort()
        for name in sorted(dirnames + filenames):
            p = Path(dirpath) / name
            rel = p.relative_to(d)
            if p.is_symlink():
                raise ProofError(f"symlink in bundle: {rel}")
            if p.is_dir():
                continue
            st = p.lstat()
            if not stat.S_ISREG(st.st_mode):
                raise ProofError(f"not a regular file: {rel}")
            if st.st_nlink > 1:
                raise ProofError(f"hard-linked file (could modify a path outside the bundle): {rel}")
            raw = p.read_bytes()
            if b"\x00" in raw:
                raise ProofError(f"unsupported binary file: {rel}")
            try:
                raw.decode("utf-8")
            except UnicodeDecodeError:
                raise ProofError(f"unsupported non-UTF-8 file: {rel}") from None
            files.append(p)
    # Every file we would hash must be one the sanitizer actually scans (it skips any path containing ".git").
    skipped = sorted(set(files) - set(sp.files_under(d)))
    if skipped:
        raise ProofError(f"file skipped by the sanitizer, refusing to hash unsanitized bytes: {skipped[0].relative_to(d)}")
    summary = d / SUMMARY
    if not summary.is_file() or summary.stat().st_size == 0:
        raise ProofError(f"{SUMMARY} is missing or empty")
    return files


def _hashes(d: Path) -> dict[str, str]:
    return {
        str((Path(dp) / n).relative_to(d)): sha256_hex((Path(dp) / n).read_bytes())
        for dp, _, names in sorted(os.walk(d, onerror=_walk_error))
        for n in sorted(names)
    }


@_proof_io()
def write_manifest(bundle: Bundle, path: Path) -> None:
    """Record the staged file hashes in a new file outside the bundle. Never overwrites or follows a symlink."""
    if path.resolve().is_relative_to(bundle.path.resolve()):
        raise ProofError("manifest must be outside the bundle directory")
    try:
        with open(path, "x", encoding="utf-8") as f:
            json.dump({"pr": bundle.pr, "head": bundle.head, "files": bundle.files}, f, sort_keys=True)
    except OSError as e:
        raise ProofError(f"cannot create manifest: {type(e).__name__}") from None


def load_manifest(path: Path, pr: int, head: str, digest: str) -> dict[str, str]:
    try:
        m = json.loads(path.read_text(encoding="utf-8"))
        if not isinstance(m, dict) or not isinstance(m.get("files"), dict):
            raise ProofError("manifest missing or unreadable")
        files = m["files"]
        ok = m["pr"] == pr and m["head"] == head and files.get(SUMMARY) == digest
    except (OSError, ValueError, KeyError):
        raise ProofError("manifest missing or unreadable") from None
    if not ok or not all(isinstance(k, str) and isinstance(v, str) for k, v in files.items()):
        raise ProofError("manifest does not match the pr, head and digest")
    return files


@_proof_io()
def stage_proof(pr: int, head: str, hosts: Sequence[str] = ()) -> Bundle:
    """Sanitize in place, re-check, freeze and hash .proofs/pr-<pr>/<head>/. Raises ProofError before any hashing."""
    _check_ids(pr, head)
    d = _bundle_dir(pr, head)
    _inspect(d)
    for check in (False, True):
        try:
            rc = sp.run(d, check=check, extra_hosts=list(hosts))
        except Exception as e:  # noqa: BLE001 - fail closed on any sanitizer failure, without its message
            raise ProofError(f"sanitizer {'check ' if check else ''}failed: {type(e).__name__}") from None
        if rc != 0:
            raise ProofError(f"sanitizer {'check ' if check else ''}reported residue or an error (exit {rc})")
    files = _inspect(d)  # the sanitizer must not have introduced anything unsafe
    for p in files:
        p.chmod(0o444)
    hashes = _hashes(d)
    return Bundle(d, pr, head, sha256_hex((d / SUMMARY).read_bytes()), hashes)


@_proof_io()
def verify_publication(bundle: Bundle, blob: bytes | None, current_head: str) -> str:
    """Return the digest when the published blob is the frozen PROOF.md and the head has not moved."""
    if not isinstance(current_head, str) or not HEAD_RE.fullmatch(current_head):
        raise ProofError("current head must be 40 lowercase hex characters")
    if current_head != bundle.head:
        raise ProofError("factory PR head moved since review")
    if _hashes(bundle.path) != bundle.files:
        raise ProofError("staged bundle changed after freezing")
    staged = (bundle.path / SUMMARY).read_bytes()
    if sha256_hex(staged) != bundle.digest:
        raise ProofError("staged PROOF.md does not match the recorded digest")
    if blob is None:
        raise ProofError("published blob not found (publication pending or interrupted)")
    if blob != staged or sha256_hex(blob) != bundle.digest:
        raise ProofError("published blob differs from the frozen PROOF.md")
    return bundle.digest


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)
    for name in ("stage", "verify"):
        s = sub.add_parser(name)
        s.add_argument("--pr", type=int, required=True)
        s.add_argument("--head", required=True)
    sub.choices["stage"].add_argument("--host", action="append", default=[])
    sub.choices["stage"].add_argument("--manifest", required=True, type=Path)
    v = sub.choices["verify"]
    v.add_argument("--digest", required=True)
    v.add_argument("--manifest", required=True, type=Path)
    v.add_argument("--blob", required=True, type=Path)
    v.add_argument("--current-head", required=True)
    args = ap.parse_args(argv)
    try:
        with _proof_io():
            if args.cmd == "stage":
                bundle = stage_proof(args.pr, args.head, args.host)
                write_manifest(bundle, args.manifest)
                print(bundle.digest)
            else:
                _check_ids(args.pr, args.head)
                d = _bundle_dir(args.pr, args.head)
                _inspect(d)
                bundle = Bundle(d, args.pr, args.head, args.digest, load_manifest(args.manifest, args.pr, args.head, args.digest))
                blob = args.blob.read_bytes() if args.blob.is_file() else None
                print(verify_publication(bundle, blob, args.current_head))
    except ProofError as e:
        print(f"factory_proof: {e}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
