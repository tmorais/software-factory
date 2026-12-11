"""Sandboxed repo workspace: every file tool goes through here, so forbidden
paths and path escapes are blocked in code, not by prompt (P08). The Cedar
policy at the landing gate re-checks the final diff."""
from __future__ import annotations

import fnmatch
import os
import shlex
import signal
import subprocess
import tempfile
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
        ok, tail, _ = self.verify_detailed(timeout_s)
        return ok, tail

    def verify_detailed(self, timeout_s: int = 1800) -> tuple[bool, str, int]:
        """Like verify, plus the exit code. Shared by the agent tool and the CI runner (ADR-0014 step 5)."""
        # Own process group: on any exit (pass, fail, timeout) kill everything the command started,
        # so backgrounded servers or grandchildren cannot outlive it and touch later checkouts.
        # Output goes to a temp file, not a pipe: a backgrounded child holding the pipe open would
        # otherwise block us until it exits.
        with tempfile.TemporaryFile(mode="w+", errors="replace") as buf:
            proc = subprocess.Popen(
                shlex.split(self.verification_command), cwd=self.root,
                stdout=buf, stderr=subprocess.STDOUT, text=True, start_new_session=True,
            )
            try:
                proc.wait(timeout=timeout_s)
            except subprocess.TimeoutExpired:
                _kill_group(proc.pid)
                proc.wait()
                raise subprocess.TimeoutExpired(proc.args, timeout_s, output=_tail(buf)) from None
            finally:
                _kill_group(proc.pid)
            return proc.returncode == 0, _tail(buf), proc.returncode


def _tail(buf, n: int = 4000) -> str:
    buf.seek(0)
    return buf.read()[-n:]


def _kill_group(pgid: int) -> None:
    try:
        os.killpg(pgid, signal.SIGKILL)
    except (ProcessLookupError, PermissionError):
        pass
