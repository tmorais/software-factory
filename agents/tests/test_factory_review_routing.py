"""Exercise the manual #161 checklists with fake operations only."""

import sys
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT))
from scripts import factory_proof as fp  # noqa: E402

HEAD = "a" * 40
REVIEW = " ".join((ROOT / ".claude/agents/pr-reviewer.md").read_text().split())


# spec: S112-7
# spec: S161-1
def test_review_routing() -> None:
    checklist = (ROOT / "CLAUDE.md").read_text().split("## Route before dispatch")[1]
    rows = [line.split("|")[1:3] for line in checklist.splitlines() if line.startswith("| ")][1:]
    assert len(rows) == 4
    assert "conflicting or multiple matches, stale head" in rows[0][0]
    assert "at A2, order and run both awaiting-human with no decision" in rows[1][0]
    assert "Other linked state" in rows[2][0]
    assert "Confirmed ordinary" in rows[3][0]
    assert "Never default to ordinary" in checklist
    assert "Repeat the trusted CLAUDE.md checklist" in REVIEW
    assert "Never update, push to, enqueue or merge the factory PR" in REVIEW
    assert "Only the Lander merges" in (ROOT / "AGENTS.md").read_text()
    assert "git push" in REVIEW and "--squash --delete-branch --match-head-commit" in REVIEW
    assert "gh run watch <id> --exit-status" in REVIEW

    def dispatch(matches: int | None, head: str, state: str) -> list[str]:
        if matches is None or matches > 1 or head != HEAD:
            row = 0
        elif matches:
            row = 1 if state == "awaiting-human" else 2
        else:
            row = 3
        action = rows[row][1].strip()
        return {
            "Hold": [],
            "Fresh Sonnet Orca pr-reviewer": ["fresh Sonnet", "decision only"],
            "Ordinary Orca review": ["proof commit", "push", "pinned squash", "main CI"],
        }[action]

    assert dispatch(0, HEAD, "") == ["proof commit", "push", "pinned squash", "main CI"]
    assert dispatch(1, HEAD, "awaiting-human") == ["fresh Sonnet", "decision only"]
    assert dispatch(1, HEAD, "running") == []
    assert dispatch(1, "b" * 40, "awaiting-human") == []
    for links in (None, 2):
        assert dispatch(links, HEAD, "awaiting-human") == []


# spec: S112-8
# spec: S161-2
def test_publish_proof(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    for instruction in (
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

    def reconcile(head: str = HEAD, *, merged: bool = False, fail_write: bool = False) -> bool:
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
    with pytest.raises(fp.ProofError, match="head moved"):
        reconcile(moved)
    assert events == []
    assert not reconcile()
    assert events[-1] == "ordinary proof pr-9"
    with pytest.raises(fp.ProofError, match="head moved"):
        reconcile(moved, merged=True)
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
    assert reconcile(merged=True)
    assert project == {"Proof": url}
    assert reconcile(merged=True)
    assert events[4:] == ["write Proof", "write Proof", url]
