"""Sandboxed repo workspace: every file tool goes through here, so forbidden
paths and path escapes are blocked in code, not by prompt (P08). The Cedar
policy at the landing gate re-checks the final diff."""
from __future__ import annotations

import fnmatch
import shlex
import subprocess
from pathlib import Path, PurePosixPath


class PolicyViolation(PermissionError):
    pass


class Workspace:
    def __init__(self, root: Path, forbidden: tuple[str, ...] = (), verification_command: str = "make verify"):
        self.root = root.resolve()
        self.forbidden = forbidden
        self.verification_command = verification_command

    def _resolve(self, rel: str) -> Path:
        p = (self.root / rel).resolve()
        if p != self.root and self.root not in p.parents:
            raise PolicyViolation(f"path escapes workspace: {rel}")
        posix = PurePosixPath(p.relative_to(self.root).as_posix())
        for pattern in self.forbidden:
            if fnmatch.fnmatch(str(posix), pattern) or posix.match(pattern):
                raise PolicyViolation(f"path {posix} matches forbidden pattern {pattern}")
        return p

    def read(self, rel: str) -> str:
        return self._resolve(rel).read_text()

    def write(self, rel: str, content: str) -> None:
        p = self._resolve(rel)
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(content)

    def list(self, rel: str = ".") -> list[str]:
        base = self._resolve(rel)
        return sorted(str(c.relative_to(self.root)) for c in base.iterdir())

    def verify(self, timeout_s: int = 1800) -> tuple[bool, str]:
        """Run the Work Order's receipt-bound verification command; the agent cannot change it."""
        proc = subprocess.run(
            shlex.split(self.verification_command), cwd=self.root,
            capture_output=True, text=True, timeout=timeout_s,
        )
        tail = (proc.stdout + proc.stderr)[-4000:]
        return proc.returncode == 0, tail
