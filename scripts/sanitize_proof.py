#!/usr/bin/env python3
"""Sanitize proof-of-work files before they are committed (ADR-0024).

Usage:
    python3 scripts/sanitize_proof.py <dir>            rewrite files in place, then re-scan
    python3 scripts/sanitize_proof.py --check <dir>    scan only; never writes

<dir> must be a directory strictly inside this repo's docs/proofs/ or .proofs/ (symlinks and `..` resolved);
`--check` also accepts those two roots themselves, in-place mode does not.
An empty argument, `/`, the home directory, a non-directory or any other path exits 2 and never writes (spec 107).

Exit codes: 0 clean, 1 residue found (file:line printed, never the secret), 2 usage error.
Redaction is idempotent: sanitizing already-sanitized text changes nothing.
Python 3.12, stdlib only.
"""

from __future__ import annotations

import argparse
import re
import socket
import sys
from collections.abc import Callable
from pathlib import Path

REDACTED = "[REDACTED]"
ALLOWED_EMAILS = frozenset({"noreply@anthropic.com", "noreply@github.com"})

EMAIL = re.compile(r"[A-Za-z0-9._%+-]+@(?:[A-Za-z0-9-]+\.)+[A-Za-z]{2,}")


def _email(m: re.Match[str]) -> str:
    return m.group(0) if m.group(0).lower() in ALLOWED_EMAILS else "[email]"


# (name, pattern, replacement). Order matters: specific token shapes first, generic assignments later.
Rule = "tuple[str, re.Pattern[str], str | Callable[[re.Match[str]], str]]"

RULES: list[Rule] = [
    (
        "env-dump",
        re.compile(r"(?m)(?:^(?:declare -x |export )?[A-Z_][A-Z0-9_]*=.*(?:\n|\Z)){3,}"),
        "[env dump removed]\n",
    ),
    (
        "pem-private-key",
        re.compile(r"-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----", re.DOTALL),
        REDACTED,
    ),
    ("github-token", re.compile(r"gh[pousr]_[A-Za-z0-9]{20,}"), REDACTED),
    ("github-pat", re.compile(r"github_pat_[A-Za-z0-9_]{20,}"), REDACTED),
    ("anthropic-key", re.compile(r"(?<![A-Za-z0-9])sk-ant-[A-Za-z0-9_-]*"), REDACTED),
    ("api-key", re.compile(r"(?<![A-Za-z0-9])sk-[A-Za-z0-9_-]{20,}"), REDACTED),
    ("aws-access-key", re.compile(r"AKIA[0-9A-Z]{16}"), REDACTED),
    (
        "auth-header",
        re.compile(
            r"(?i)(\bauthorization\s*[:=]\s*)(?!(?:(?:bearer|basic|token)\s+)?\[REDACTED\])"
            r"((?:(?:bearer|basic|token)\s+)?)[^\s\"']+"
        ),
        r"\1\2" + REDACTED,
    ),
    (
        "bearer",
        re.compile(r"(?i)(\bbearer\s+)[A-Za-z0-9._~+/=-]{8,}"),
        r"\1" + REDACTED,
    ),
    (
        "secret-assignment",
        re.compile(
            r"(?i)\b([A-Za-z0-9_]*(?:password|passwd|secret|token|api_key)[\"']?\s*[:=]\s*[\"']?)"
            r"(?!\[REDACTED\])([^\s\"',;)}]+)"
        ),
        r"\1" + REDACTED,
    ),
    (
        "dsn-credentials",
        re.compile(r"\b([a-z][a-z0-9+.-]*)://[^\s/@:]+(?::[^\s/@]*)?@"),
        r"\1://[REDACTED]@",
    ),
    ("home-path", re.compile(r"/(?:Users|home)/[^/\s]+"), "~"),
    ("email", EMAIL, _email),
]

# Independent verification scan: what the reviewer's grep looks for. Anything here after redaction is residue.
RESIDUE: list[tuple[str, re.Pattern[str]]] = [
    ("github-token", re.compile(r"gh[pousr]_[A-Za-z0-9]{20,}")),
    ("github-pat", re.compile(r"github_pat_")),
    ("anthropic-key", re.compile(r"sk-ant-")),
    ("api-key", re.compile(r"(?<![A-Za-z0-9])sk-[A-Za-z0-9_-]{20,}")),
    ("aws-access-key", re.compile(r"AKIA[0-9A-Z]{16}")),
    ("private-key", re.compile(r"BEGIN [A-Z ]*PRIVATE KEY")),
    ("home-path", re.compile(r"/Users/|/home/")),
]


def hostnames(extra: list[str]) -> list[str]:
    names: set[str] = set(extra)
    try:
        full = socket.gethostname()
    except OSError:
        full = ""
    if full:
        names.add(full)
        names.add(full.split(".")[0])
    return sorted((n for n in names if len(n) >= 4 and n.lower() not in {"localhost", "host"}), key=len, reverse=True)


def host_rule(names: list[str]) -> Rule | None:
    if not names:
        return None
    alt = "|".join(re.escape(n) for n in names)
    return ("hostname", re.compile(rf"(?i)(?<![A-Za-z0-9-])(?:{alt})(?![A-Za-z0-9-])"), "[host]")


def _line(text: str, pos: int) -> int:
    return text.count("\n", 0, pos) + 1


def redact(text: str, rules: list[Rule]) -> tuple[str, list[tuple[int, str]]]:
    """Apply every rule in order. Returns the new text and (line, rule) for each change."""
    hits: list[tuple[int, str]] = []
    for name, pat, repl in rules:
        for m in pat.finditer(text):
            new = m.expand(repl) if isinstance(repl, str) else repl(m)
            if new != m.group(0):
                hits.append((_line(text, m.start()), name))
        text = pat.sub(repl, text)
    return text, hits


def residue(text: str) -> list[tuple[int, str]]:
    out: list[tuple[int, str]] = []
    for name, pat in RESIDUE:
        out.extend((_line(text, m.start()), name) for m in pat.finditer(text))
    out.extend(
        (_line(text, m.start()), "email") for m in EMAIL.finditer(text) if m.group(0).lower() not in ALLOWED_EMAILS
    )
    return sorted(out)


def files_under(root: Path) -> list[Path]:
    return sorted(p for p in root.rglob("*") if p.is_file() and not p.is_symlink() and ".git" not in p.parts)


REPO_ROOT = Path(__file__).resolve().parents[1]
ALLOWED_PARENTS = ("docs/proofs", ".proofs")


def refusal(arg: str, *, check: bool = False) -> str | None:
    """Return why `arg` may not be sanitized, or None when it is a directory under an allowed proof root.

    In place mode only subdirectories qualify. `--check` is read-only, so it also accepts the roots themselves
    (CI scans the whole docs/proofs tree)."""
    if not arg.strip():
        return "empty path"
    resolved = Path(arg).resolve()
    if resolved == Path(resolved.anchor):
        return f"refusing the filesystem root: {resolved}"
    if resolved == Path.home().resolve():
        return f"refusing the home directory: {resolved}"
    if not resolved.is_dir():
        return f"not a directory: {arg}"
    for parent in ALLOWED_PARENTS:
        base = (REPO_ROOT / parent).resolve()
        if resolved.is_relative_to(base) and (check or resolved != base):
            return None
    return f"not under {' or '.join(p + '/' for p in ALLOWED_PARENTS)} of this repo: {resolved}"


def run(root: Path, *, check: bool, extra_hosts: list[str]) -> int:
    rules = list(RULES)
    hr = host_rule(hostnames(extra_hosts))
    if hr:
        rules.append(hr)
    bad = 0
    for path in files_under(root):
        raw = path.read_bytes()
        text = raw.decode("utf-8", errors="surrogateescape")
        new, hits = redact(text, rules)
        if check:
            findings = hits + residue(new)
        else:
            if new != text:
                path.write_bytes(new.encode("utf-8", errors="surrogateescape"))
            findings = residue(new)
        for line, name in sorted(set(findings)):
            print(f"{path}:{line}: {name}")
            bad += 1
    if bad:
        print(f"sanitize_proof: {bad} finding(s) remain; do not commit this proof", file=sys.stderr)
        return 1
    print(f"sanitize_proof: clean ({root})")
    return 0


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("dir")
    ap.add_argument("--check", action="store_true", help="scan only; exit non-zero if anything would be redacted")
    ap.add_argument("--host", action="append", default=[], help="extra hostname to redact (repeatable)")
    args = ap.parse_args(argv)
    why = refusal(args.dir, check=args.check)
    if why:
        print(f"sanitize_proof: {why}", file=sys.stderr)
        return 2
    return run(Path(args.dir), check=args.check, extra_hosts=args.host)


if __name__ == "__main__":
    sys.exit(main())
