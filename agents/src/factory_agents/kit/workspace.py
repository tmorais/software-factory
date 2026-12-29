"""Sandboxed repo workspace: every file tool goes through here, so forbidden
paths and path escapes are blocked in code, not by prompt (P08). The Cedar
policy at the landing gate re-checks the final diff."""
from __future__ import annotations

import fnmatch
import os
import shlex
import signal
import stat
import subprocess
import tempfile
import time
from pathlib import Path, PurePosixPath


# Spec 298: all a verification command inherits. The Go, Python and pip names are the ones the images set
# (deploy/docker/agent.Dockerfile); anything else the service was started with stays in the service.
COMMAND_ENV = (
    "PATH", "HOME", "LANG", "LC_ALL", "TMPDIR",
    "GOTOOLCHAIN", "GOPROXY", "GOSUMDB", "GOFLAGS", "GOMODCACHE", "GOCACHE", "GOTMPDIR",
    "PYTHONDONTWRITEBYTECODE", "PYTHONUNBUFFERED", "PIP_NO_CACHE_DIR", "PIP_DISABLE_PIP_VERSION_CHECK",
)


class PolicyViolation(PermissionError):
    pass


# Bounds are sized for a 16k-token context, about half of it left for input (spec 256).
MAX_READ_CHARS = 8_000
MAX_FILE_CHARS = 5_000_000  # most of one file that a ranged read or an edit will load
MAX_QUERY_CHARS = 200
MAX_MATCHES = 40
MAX_RESULT_CHARS = 4_000
MAX_LINE_CHARS = 160
MAX_SEARCH_ENTRIES = 20_000
MAX_SEARCH_FILE_BYTES = 1_000_000
MAX_SEARCH_BYTES = 32_000_000
MAX_SEARCH_SECONDS = 10.0
MAX_GUIDANCE_CHARS = 65_536  # what is read; the prompt keeps far less
SKIP_DIRS = frozenset({
    ".git", "node_modules", "vendor", ".venv", "venv", "__pycache__", ".pytest_cache", ".mypy_cache",
    ".ruff_cache", ".tox", ".cache", ".gradle", ".terraform", ".next", ".codegraph",
})


class Workspace:
    def __init__(self, root: Path, forbidden: tuple[str, ...] = (), verification_command: str = "make verify"):
        self.root = root.resolve()
        self.forbidden = forbidden
        self.verification_command = verification_command
        self.deadline: float | None = None  # time.monotonic() value `verify` may not outlast
        self.failed_verifies = 0
        self.verified = False  # the last verify passed and nothing was changed through this object since

    def _resolve(self, rel: str) -> Path:
        p = (self.root / rel).resolve()
        if p != self.root and self.root not in p.parents:
            raise PolicyViolation(f"path escapes workspace: {rel}")
        posix = PurePosixPath(p.relative_to(self.root).as_posix())
        for pattern in self.forbidden:
            if fnmatch.fnmatch(str(posix), pattern) or posix.match(pattern):
                raise PolicyViolation(f"path {rel} matches forbidden pattern {pattern}")
        return p

    def read(self, rel: str) -> str:
        return self._resolve(rel).read_text()

    def _regular(self, rel: str) -> Path:
        """An existing regular file. Opening a FIFO or device could block for ever."""
        p = self._resolve(rel)
        if not stat.S_ISREG(p.stat().st_mode):
            raise ValueError(f"{rel} is not a regular file")
        return p

    def read_part(self, rel: str, start_line: int | None = None, end_line: int | None = None,
                  line_numbers: bool = False) -> str:
        """Lines start_line..end_line (1-based, inclusive), cut at MAX_READ_CHARS with a note."""
        start = 1 if start_line is None else start_line
        if start < 1 or (end_line is not None and end_line < start):
            raise ValueError("bad line range: need 1 <= start_line <= end_line")
        with self._regular(rel).open(encoding="utf-8") as f:
            text = f.read(MAX_FILE_CHARS + 1)
        partial = len(text) > MAX_FILE_CHARS
        lines = _lines(text[:MAX_FILE_CHARS])
        if start > len(lines) and start > 1:
            raise ValueError(f"start_line {start} is past the last line ({len(lines)})")
        stop = len(lines) if end_line is None else min(end_line, len(lines))
        out, size = [], 0
        for number in range(start, stop + 1):
            line = lines[number - 1]
            if line_numbers:
                line = f"{number}\t{line}"
            if size + len(line) > MAX_READ_CHARS:
                if not out:
                    out.append(line[:MAX_READ_CHARS] + f"\n[cut off inside line {number}: it is too long to show; "
                               f"continue with start_line={number + 1}]")
                else:
                    out.append(f"[cut off before line {number} of {len(lines)}; "
                               f"continue with start_line={number}]")
                return "".join(out)
            out.append(line)
            size += len(line)
        if partial and stop == len(lines):
            out.append(f"\n[cut off: only the first {MAX_FILE_CHARS} characters of the file can be read]")
        return "".join(out)

    def edit(self, rel: str, old: str, new: str) -> None:
        """Replace text that occurs exactly once, or change nothing and say why."""
        if not old or old == new:
            raise ValueError("old must be non-empty and differ from new")
        p = self._regular(rel)
        if p.stat().st_size > MAX_FILE_CHARS:
            raise ValueError(f"{rel} is too large to edit")
        try:
            data = p.read_bytes().decode("utf-8")  # bytes, so line endings survive
        except UnicodeDecodeError:
            raise ValueError(f"{rel} is not UTF-8 text") from None
        crlf = data.count("\r\n")
        # In a CRLF file, plain newlines mean CRLF; in a mixed one only if old does not match as written.
        if crlf and "\r" not in old + new and (crlf == data.count("\n") or old not in data):
            old, new = old.replace("\n", "\r\n"), new.replace("\n", "\r\n")
        first = data.find(old)
        if first < 0:
            raise ValueError(f"old text not found in {rel}; copy it exactly from the file, without line numbers")
        second = data.find(old, first + 1)  # not str.count: it misses overlapping matches
        if second >= 0:
            a, b = (data.count("\n", 0, i) + 1 for i in (first, second))
            raise ValueError(f"old text occurs more than once in {rel} (lines {a} and {b}); "
                             "add surrounding lines to make it unique")
        self.verified = False
        p.write_bytes((data[:first] + new + data[first + len(old):]).encode("utf-8"))

    def longer_than_one_read(self, rel: str) -> bool:
        p = self._resolve(rel)
        if not p.is_file():
            return False
        with p.open(encoding="utf-8", errors="replace") as f:
            return len(f.read(MAX_READ_CHARS + 1)) > MAX_READ_CHARS

    def search(self, query: str, rel: str = ".") -> str:
        """Literal search. Forbidden files are skipped without a trace; symlinks are never opened."""
        if not query or "\n" in query or len(query) > MAX_QUERY_CHARS:
            raise ValueError(f"query must be one non-empty line of at most {MAX_QUERY_CHARS} characters")
        base = self._resolve(rel)
        if not base.exists():
            raise ValueError(f"no such path: {rel}")
        deadline = time.monotonic() + MAX_SEARCH_SECONDS
        hits: list[str] = []
        chars = scanned = large = 0
        cut = ""
        for p in self._walk(base):
            if p is None or scanned > MAX_SEARCH_BYTES or time.monotonic() > deadline:
                cut = "search stopped at its file, size or time limit; the rest was not searched"
                break
            try:
                info = p.lstat()
                if not stat.S_ISREG(info.st_mode):
                    continue
                name = p.relative_to(self.root).as_posix()
                self._resolve(name)
                if info.st_size > MAX_SEARCH_FILE_BYTES:
                    large += 1
                    continue
                with p.open("rb") as f:
                    data = f.read(MAX_SEARCH_FILE_BYTES)
            except (OSError, PolicyViolation, RuntimeError):
                continue
            scanned += len(data)
            if b"\0" in data:
                continue
            text = data.decode("utf-8", errors="replace")
            if query not in text:
                continue
            for number, line in enumerate(_lines(text.replace("\r\n", "\n").replace("\r", "\n")), 1):
                at = line.find(query)
                if at < 0:
                    continue
                begin = max(0, at - MAX_LINE_CHARS // 4) if len(line) > MAX_LINE_CHARS else 0
                name = name.encode("utf-8", "replace").decode()  # a non-UTF-8 file name must not break the reply
                hit = f"{name}:{number}: {line[begin:begin + MAX_LINE_CHARS].rstrip()}"
                if len(hits) >= MAX_MATCHES or chars + len(hit) > MAX_RESULT_CHARS:
                    cut = "more matches not shown; narrow the query or path"
                    break
                hits.append(hit)
                chars += len(hit) + 1
            if cut:
                break
        out = hits or ["no matches in the part searched" if cut or large else "no matches"]
        if cut:
            out.append(f"[cut off: {cut}]")
        if large:
            out.append(f"[not searched: {large} file(s) over {MAX_SEARCH_FILE_BYTES} bytes]")
        return "\n".join(out)

    def _walk(self, base: Path):
        """Files under base in name order without following links; yields None at the entry limit."""
        if not base.is_dir():
            yield base
            return
        entries = 0
        for top, dirs, files in os.walk(base):
            entries += len(dirs) + len(files)
            if entries > MAX_SEARCH_ENTRIES:
                yield None
                return
            dirs[:] = sorted(d for d in dirs if d not in SKIP_DIRS)
            for name in sorted(files):
                yield Path(top, name)

    def read_guidance(self) -> str:
        """The checked-out AGENTS.md, for the system prompt only; the tools' forbidden paths are unchanged.
        A symlink is ignored: it could point at a forbidden file."""
        p = self.root / "AGENTS.md"
        try:
            if not stat.S_ISREG(p.lstat().st_mode):
                return ""
            with p.open(encoding="utf-8") as f:
                return f.read(MAX_GUIDANCE_CHARS)
        except (OSError, UnicodeDecodeError):
            return ""

    def write(self, rel: str, content: str) -> None:
        p = self._resolve(rel)
        p.parent.mkdir(parents=True, exist_ok=True)
        self.verified = False
        p.write_text(content)

    def list(self, rel: str = ".") -> list[str]:
        base = self._resolve(rel)
        return sorted(str(c.relative_to(self.root)) for c in base.iterdir())

    def verify(self, timeout_s: int = 1800) -> tuple[bool, str]:
        """Run the Work Order's receipt-bound verification command; the agent cannot change it."""
        self.verified = False
        if self.deadline is not None:
            left = self.deadline - time.monotonic()
            if left <= 0:
                return False, "not run: the run deadline has passed"
            timeout_s = min(timeout_s, left)
        ok = False
        try:
            ok, tail, _ = self.verify_detailed(timeout_s)
        finally:  # a timeout or a command that cannot start is a failed attempt too
            self.failed_verifies += not ok
        self.verified = ok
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
                env={k: os.environ[k] for k in COMMAND_ENV if k in os.environ},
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


def _lines(text: str) -> list[str]:
    """Split on "\n" only, keeping it, so search and read agree on line numbers."""
    parts = text.split("\n")
    last = parts.pop()
    return [part + "\n" for part in parts] + ([last] if last else [])


def _tail(buf, n: int = 4000) -> str:
    buf.seek(0)
    return buf.read()[-n:]


def _kill_group(pgid: int) -> None:
    try:
        os.killpg(pgid, signal.SIGKILL)
    except (ProcessLookupError, PermissionError):
        pass
