"""Read-only view of the Work Order v0 contract (contracts/workorder/v0).

The Go control plane validates the full contract and charter rules; agents only
read the fields they need and refuse to start on a schema they do not know.
"""
from __future__ import annotations

from dataclasses import dataclass, field
from typing import Any

SUPPORTED_SCHEMA = "v0"


class UnsupportedWorkOrder(ValueError):
    pass


@dataclass(frozen=True)
class WorkOrder:
    id: str
    repo: str
    base_branch: str
    work_class: str
    autonomy_level: str
    verification_command: str
    max_usd: float
    forbidden_paths: tuple[str, ...] = field(default_factory=tuple)
    intent_ref: str | None = None
    units: tuple[str, ...] = field(default_factory=tuple)

    @property
    def shadow(self) -> bool:
        return self.autonomy_level == "A0"

    @classmethod
    def from_dict(cls, d: dict[str, Any]) -> "WorkOrder":
        if d.get("schema_version") != SUPPORTED_SCHEMA:
            raise UnsupportedWorkOrder(f"schema_version {d.get('schema_version')!r} not supported")
        try:
            policy = d["policy"]
            return cls(
                id=d["id"],
                repo=d["target"]["repo"],
                base_branch=d["target"]["base_branch"],
                work_class=d["work_class"],
                autonomy_level=d["autonomy_level"],
                verification_command=d["plan"]["verification_command"],
                max_usd=float(policy["budget"]["max_usd"]),
                forbidden_paths=tuple(policy.get("forbidden_paths") or ()),
                intent_ref=d.get("intent_ref"),
                units=tuple(d["plan"].get("units") or ()),
            )
        except KeyError as e:
            raise UnsupportedWorkOrder(f"missing field {e}") from e
