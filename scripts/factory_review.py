"""Trusted independent reviewer helpers for #158. Never run in the candidate checkout."""

from collections.abc import Callable
from dataclasses import dataclass
import re
from typing import Any

from scripts.factory_proof import Bundle, SUMMARY, verify_publication

REVIEWER = "agent://reviewer/pr-reviewer@software-factory"
GATES = {"base", "ci", "scope", "invariants", "decisions", "suites", "spec", "hygiene", "security"}
SUITES = {"lint", "unit", "e2e", "postgres"}
Request = Callable[..., tuple[int, dict[str, Any]]]
Forge = Callable[[str, int], dict[str, Any]]


class Hold(Exception):
    """Stop and reconcile manually. Never replay a potentially delivered signal."""


@dataclass(frozen=True)
class Trace:
    scenario: str
    test: str
    location: str
    assertion: str
    meaningful: bool  # independent reviewer's judgment of the assertion
    result: str


@dataclass(frozen=True)
class Review:
    order: str
    repo: str
    proof: Bundle
    independent: bool
    gates: dict[str, bool]
    suites: dict[str, bool]
    scenarios: frozenset[str]
    trace: tuple[Trace, ...]
    needs_human: bool
    cleared_head: str | None = None
    gates_repeated: bool = False


def check_review(review: Review) -> str:
    """Return the rejection reason, or an empty string for approval."""
    proof = review.proof
    if review.repo != "tmorais/software-factory":
        raise Hold("outside reviewer delegation")
    if review.independent is not True or not re.fullmatch(r"wo-[0-9]{4}-[0-9]{6}", review.order):
        raise Hold("independent review and valid order required")
    if review.needs_human is not False and not (
        review.needs_human is True and review.cleared_head == proof.head and review.gates_repeated is True
    ):
        raise Hold("verify owner clearance against this diff and repeat gates")
    # Before publication, compare the local summary against the frozen manifest.
    verify_publication(proof, (proof.path / SUMMARY).read_bytes(), proof.head)
    if not review.scenarios or any(not re.fullmatch(r"S[0-9]+-[0-9]+", s) for s in review.scenarios):
        raise Hold("scenario inventory required")
    covered = {
        row.scenario
        for row in review.trace
        if row.test.strip()
        and re.fullmatch(r"\S+:[1-9][0-9]*", row.location)
        and row.assertion.strip()
        and row.meaningful is True
        and row.result == "pass"
    }
    missing = review.scenarios - covered
    if review.suites.keys() != SUITES or any(v is not True for v in review.suites.values()):
        raise Hold("incomplete or unsuccessful suites")
    if review.gates.keys() != GATES:
        raise Hold("incomplete gates")
    for gate, passed in review.gates.items():
        if passed is not True and not (gate == "spec" and missing and passed is False):
            raise Hold("unresolved gate")
    return "missing coverage " + ", ".join(sorted(missing)) if missing else ""


def submit_decision(review: Review, api: Request, forge: Forge, token: str) -> str:
    """Use a trusted local single-attempt JSON transport and GitHub REST PR lookup.

    api(method, path, **kwargs) returns (HTTP status, decoded JSON). Disable
    redirects and retries. Any error after POST requires manual reconciliation.
    """
    reason = check_review(review)
    proof = review.proof
    if not token.isascii() or not token.isprintable() or not re.fullmatch(r"[^\s,]{64,}", token, re.ASCII):
        raise Hold("invalid reviewer credential")
    path = f"/v1/workorders/{review.order}"

    def get(url: str) -> dict[str, Any]:
        status, data = api("GET", url)
        if status != 200:
            raise Hold("factory read failed")
        return data

    def read_order() -> dict[str, Any]:
        record = get(path)
        if not isinstance(record.get("run"), dict):
            raise Hold("workflow state unavailable")
        wo, run = record["work_order"], record["run"]
        if (
            wo["id"] != review.order
            or wo["target"]["repo"] != review.repo
            or wo["target"]["base_branch"] != "main"
            or run["head_sha"] != proof.head
            or type(run["pr_number"]) is not int
            or run["pr_number"] != proof.pr
        ):
            raise Hold("order does not match review")
        return record

    record = read_order()
    wo, run = record["work_order"], record["run"]
    if (
        record["status"] != "awaiting-human"
        or run["status"] != "awaiting-human"
        or "decision" in run
        or wo["autonomy_level"] != "A2"
        or wo["work_class"] not in ("feature", "refactor", "bugfix")
    ):
        raise Hold("order not eligible for reviewer decision")
    system = get("/v1/system")
    # Each class entry includes the global kill decision (#156).
    flags = [f for f in system["kill_switch"] if f["work_class"] == wo["work_class"]]
    if len(flags) != 1 or any(
        f["killed"] is not False or "error" in f for f in (flags[0], system["self_hosting_kill"])
    ):
        raise Hold("kill state unknown or active")
    pr = forge(review.repo, proof.pr)
    if (
        pr["base"]["repo"]["full_name"] != review.repo
        or pr["base"]["ref"] != "main"
        or pr["number"] != proof.pr
        or pr["state"] != "open"
        or pr["head"]["sha"] != proof.head
    ):
        raise Hold("forge PR changed")

    decision = dict(by=REVIEWER, approve=not reason, head_sha=proof.head, proof_ref=proof.digest)
    body = decision.copy()
    if reason:
        body["reason"] = reason
    status, response = api(
        "POST", path + "/decision", json=body, headers={"Authorization": f"Bearer {token}"}
    )
    if status != 202 or response != {"status": "decision-sent"}:
        raise Hold("decision delivery unconfirmed")
    recorded = read_order()["run"].get("decision")
    if recorded != decision or recorded["approve"] is not decision["approve"]:
        raise Hold("decision record unconfirmed")
    return reason
