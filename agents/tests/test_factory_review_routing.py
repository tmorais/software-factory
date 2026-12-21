"""Exercise the manual #161 checklists with fake operations only."""

import sys
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT))
from scripts import factory_proof as fp
from scripts import factory_review as fr

HEAD = "a" * 40
REVIEW = " ".join((ROOT / ".claude/agents/pr-reviewer.md").read_text().split())


CHECKLIST = (ROOT / "CLAUDE.md").read_text().split("## Route before dispatch")[1]
ROWS = [line.split("|")[1:3] for line in CHECKLIST.splitlines() if line.startswith("| ")][1:]


def dispatch(
    matches: int | None,
    head: str,
    state: str,
    *,
    pr: int = 7,
    order: str = "wo-7",
    decision: dict[str, object] | None = None,
    bundle: fp.Bundle | None = None,
) -> str:
    """Apply the first matching instruction to synthetic forge and Work Order reads."""
    for evidence, action in ROWS:
        if "Failed read" in evidence:
            applies = matches not in (0, 1) or head != HEAD or pr != 7 or order != "wo-7"
        elif "both awaiting-human" in evidence:
            applies = matches == 1 and state == "awaiting-human" and decision is None and bundle is None
        elif "Recorded approval" in evidence:
            applies = (
                matches == 1
                and bundle is not None
                and bundle.pr == pr
                and bundle.head == head
                and decision is not None
                and decision.get("approve") is True
                and decision.get("by") == fr.REVIEWER
                and decision.get("head_sha") == head
                and decision.get("proof_ref") == bundle.digest
            )
        elif "Other linked state" in evidence:
            applies = matches == 1 or decision is not None or bundle is not None
        else:
            assert "Confirmed ordinary" in evidence
            applies = matches == 0
        if applies:
            return action.strip()
    raise AssertionError("no routing instruction")


# spec: S112-7
# spec: S161-1
def test_review_routing() -> None:
    checklist = CHECKLIST
    assert "conflicting or multiple matches, stale head" in ROWS[0][0]
    assert "at A2, order and run both awaiting-human with no decision" in ROWS[1][0]
    assert len(ROWS) == 5
    assert "Recorded approval" in ROWS[2][0] and "frozen proof digest D" in ROWS[2][0]
    assert "separate publication-only Orca task spec" in checklist
    assert "Never replay a decision" in checklist
    assert "Never default to ordinary" in checklist
    assert "Repeat the trusted CLAUDE.md checklist" in REVIEW
    assert "Never update, push to, enqueue or merge the factory PR" in REVIEW
    assert "Only the Lander merges" in (ROOT / "AGENTS.md").read_text()
    assert "git push" in REVIEW and "--squash --delete-branch --match-head-commit" in REVIEW
    assert "gh run watch <id> --exit-status" in REVIEW

    def transcript(matches: int | None, head: str, state: str) -> list[str]:
        action = dispatch(matches, head, state)
        return {
            "Hold": [],
            "Fresh Sonnet Orca pr-reviewer": ["fresh Sonnet", "decision only"],
            "Ordinary Orca review": ["proof commit", "push", "pinned squash", "main CI"],
        }[action]

    assert transcript(0, HEAD, "") == ["proof commit", "push", "pinned squash", "main CI"]
    assert transcript(1, HEAD, "awaiting-human") == ["fresh Sonnet", "decision only"]
    assert transcript(1, HEAD, "running") == []
    assert transcript(1, "b" * 40, "awaiting-human") == []
    for links in (None, 2):
        assert transcript(links, HEAD, "awaiting-human") == []


# spec: S112-8
# spec: S161-2
# spec: S49-18
# spec: S114-18
def test_publish_proof(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    for instruction in (
        "On first entry and every retry repeat the CLAUDE.md route",
        "Never replay a decision",
        "separate tracked docs-only PR M from main",
        "fresh independent ordinary reviewer",
        "docs/proofs/pr-M/",
        "verify readback",
        "repair only missing writes",
    ):
        assert instruction in REVIEW
    monkeypatch.setattr(fp.sp, "REPO_ROOT", tmp_path)
    stage = tmp_path / ".proofs/pr-7" / HEAD
    stage.mkdir(parents=True)
    (stage / "PROOF.md").write_bytes(b"reviewed\n")
    (stage / "unit.log").write_bytes(b"PASS\n")
    bundle = fp.stage_proof(7, HEAD)
    digest = fp.sha256_hex(b"reviewed\n")
    published: dict[str, bytes] = {}
    url = "https://github.com/tmorais/software-factory/blob/main/docs/proofs/pr-7/PROOF.md"
    events: list[str] = []
    project: dict[str, str] = {}

    assert dispatch(1, HEAD, "awaiting-human") == "Fresh Sonnet Orca pr-reviewer"
    approval = {"by": fr.REVIEWER, "approve": True, "head_sha": HEAD, "proof_ref": digest}
    assert dispatch(1, HEAD, "approved", decision=approval, bundle=bundle) == "Publication only"

    def reconcile(
        head: str = HEAD,
        *,
        merged: bool = False,
        fail_write: bool = False,
        record: dict[str, object] | None = approval,
        matches: int | None = 1,
        pr: int = 7,
        order: str = "wo-7",
    ) -> bool:
        action = dispatch(
            matches,
            head,
            "landed" if merged else "approved",
            pr=pr,
            order=order,
            decision=record,
            bundle=bundle,
        )
        if action == "Hold":
            return False
        assert action == "Publication only"
        if not events:
            assert fp.verify_publication(bundle, (stage / "PROOF.md").read_bytes(), head) == digest
            events.extend(["tracked issue #8", "PR 9 from main closes #8 exempt: docs-only"])
            published.update({name: (stage / name).read_bytes() for name in bundle.files})
            events.extend(["independent provenance check", "ordinary proof pr-9"])
        if not merged:
            return False
        assert fp.verify_publication(bundle, published.get("PROOF.md"), head) == digest
        if {name: fp.sha256_hex(data) for name, data in published.items()} != bundle.files:
            return False
        if "Proof" not in project:
            events.append("write Proof")
            if fail_write:
                return False
            project["Proof"] = url
        if project["Proof"] != url:
            return False
        if url not in events:
            events.append(url)
        return True

    moved = "b" * 40
    assert dispatch(1, HEAD, "approved", decision=approval) == "Hold"
    for invalid in (
        None,
        {},
        approval | {"approve": False},
        approval | {"by": "other"},
        approval | {"head_sha": moved},
        approval | {"proof_ref": "0" * 64},
    ):
        assert not reconcile(record=invalid)
    for links in (None, 0, 2):
        assert not reconcile(matches=links)
    assert not reconcile(pr=8)
    assert not reconcile(order="wo-8")
    assert dispatch(1, HEAD, "awaiting-human", bundle=bundle) == "Hold"
    with pytest.raises(fp.ProofError, match="head moved"):
        fp.verify_publication(bundle, (stage / "PROOF.md").read_bytes(), moved)
    assert not reconcile(moved)
    assert events == []
    assert not reconcile()
    assert events[-1] == "ordinary proof pr-9"
    assert not reconcile(moved, merged=True)
    with pytest.raises(fp.ProofError, match="head moved"):
        fp.verify_publication(bundle, published["PROOF.md"], moved)
    published["PROOF.md"] = b"reviewed"
    with pytest.raises(fp.ProofError, match="differs"):
        reconcile(merged=True)
    # Restore the fake forge fixture between independent reads.
    published["PROOF.md"] = b"reviewed\n"
    published["unit.log"] = b"changed"
    assert not reconcile(merged=True)
    assert not project
    published["unit.log"] = b"PASS\n"
    assert not reconcile(merged=True, fail_write=True)
    assert not project and url not in events
    assert not reconcile(merged=True, record=None)
    assert not reconcile(merged=True, record=approval | {"proof_ref": "0" * 64})
    assert not project
    assert reconcile(merged=True)
    assert project == {"Proof": url}
    assert project["Proof"] == f"https://github.com/tmorais/software-factory/blob/main/docs/proofs/pr-{bundle.pr}/PROOF.md"
    assert fp.verify_publication(bundle, published["PROOF.md"], approval["head_sha"]) == approval["proof_ref"]
    assert reconcile(merged=True)
    assert events[4:] == ["write Proof", "write Proof", url]
