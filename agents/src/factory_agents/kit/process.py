"""Process hardening shared by the services that run repository-controlled commands."""
from __future__ import annotations

import ctypes
import sys

_PR_SET_DUMPABLE = 4


def not_dumpable() -> None:
    """On Linux, stop processes this one starts from reading its memory, environment or descriptors (spec 298)."""
    if sys.platform != "linux":
        return
    if ctypes.CDLL(None).prctl(_PR_SET_DUMPABLE, 0, 0, 0, 0) != 0:
        raise RuntimeError("prctl(PR_SET_DUMPABLE) failed")
