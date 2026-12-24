"""A task tree is a dict of relative POSIX path to bytes, moved between containers as a tar (spec 258)."""
from __future__ import annotations

import io
import tarfile
from pathlib import Path, PurePosixPath

_IGNORED = {"__pycache__", ".pytest_cache", ".git"}


def read_tree(root: Path) -> dict[str, bytes]:
    """Regular files under root. Symlinks and special files are dropped: a tree the agent touched is untrusted."""
    files = {}
    for path in sorted(root.rglob("*")):
        rel = path.relative_to(root)
        if _IGNORED.isdisjoint(rel.parts) and not path.is_symlink() and path.is_file():
            files[rel.as_posix()] = path.read_bytes()
    return files


def write_tree(files: dict[str, bytes], root: Path) -> None:
    root.mkdir(parents=True, exist_ok=True)
    for name, data in files.items():
        path = root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(data)


def pack(files: dict[str, bytes]) -> bytes:
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w") as tar:
        for name, data in sorted(files.items()):
            info = tarfile.TarInfo(name)
            info.size, info.mode = len(data), 0o644
            tar.addfile(info, io.BytesIO(data))
    return buf.getvalue()


def unpack(blob: bytes) -> dict[str, bytes]:
    """Regular files with relative, non-escaping names only."""
    files = {}
    with tarfile.open(fileobj=io.BytesIO(blob), mode="r") as tar:
        for member in tar:
            path = PurePosixPath(member.name)
            if member.isfile() and path.parts and not path.is_absolute() and ".." not in path.parts:
                files[path.as_posix()] = tar.extractfile(member).read()
    return files
