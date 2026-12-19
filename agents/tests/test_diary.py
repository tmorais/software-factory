import json
from pathlib import Path

import pytest
from factory_agents.diary import extract, rebuild, synthesize

HEADER = "| Command | Exit | Result |\n|---|---|---|\n"
RACE = "| go test -race -count=5 ./internal/api | 0 | pass |\n"


def proof(root: Path, pr: int, issue: int, body: str) -> Path:
    folder = root / "proofs" / f"pr-{pr}"
    folder.mkdir(parents=True)
    (folder / "PROOF.md").write_text(f"# PR #{pr} · Issue #{issue}\n{HEADER}{body}")
    return folder


# spec: S147-1
def test_attempts(tmp_path):
    folder = proof(
        tmp_path,
        10,
        9,
        "The first make test-pg attempt failed only because host port 55432 was occupied\n"
        + HEADER
        + "| make test-pg | 0 | ok |\n| make test | 2 | error |\n",
    )
    (folder / "pg.log").write_text("--- SKIP: TestPostgresStoreContract (0.00s)\n")
    (folder / "e2e.log").write_text(
        "ok  github.com/tmorais/software-factory/test/e2e 2.1s\n"
    )
    (diary,) = extract(tmp_path / "proofs")
    assert diary["issue"] == 9
    assert [
        (a["outcome"], a["reason"], a["source"]) for a in diary["attempts"][:5]
    ] == [
        ("failed", "port occupied", "PROOF.md#L4"),
        ("passed", None, "PROOF.md#L7"),
        ("failed", None, "PROOF.md#L8"),
        ("skipped", None, "pg.log#L1"),
        ("passed", None, "e2e.log#L1"),
    ]


# spec: S147-2
def test_partial_and_private(tmp_path):
    (tmp_path / "diary").mkdir()
    folder = proof(
        tmp_path,
        1,
        3,
        "| make test | 0 |\n| make test-pg | ? | pass |\n"
        "| make lint | 0 | TOKEN_PRIVATE |\n| TOKEN_PRIVATE | 0 | pass |\n",
    )
    (folder / "pg.log").write_bytes(b"\xffTOKEN_PRIVATE")
    (folder / "e2e.log").write_text(
        "ok  github.com/tmorais/software-factory/test/e2e ...s\n"
    )
    (tmp_path / "proofs/pr-2").mkdir()
    (tmp_path / "proofs/pr-TOKEN_PRIVATE").mkdir()
    (tmp_path / "proofs/pr-3").symlink_to(folder)
    rebuild(tmp_path)
    snapshot, missing = json.loads((tmp_path / "diary/tasks.json").read_text())
    assert missing["issue"] is None
    assert all(a["outcome"] == "unknown" for a in missing["attempts"])
    assert [a["action"] for a in snapshot["attempts"] if a["outcome"] != "unknown"] == [
        "make lint"
    ]
    for file in (tmp_path / "diary").iterdir():
        assert "TOKEN_PRIVATE" not in file.read_text()
    path = tmp_path / "diary/tasks.json"
    path.unlink()
    path.symlink_to(folder / "PROOF.md")
    with pytest.raises(ValueError):
        rebuild(tmp_path)


# spec: S147-3
def test_threshold(tmp_path):
    for pr, issue in enumerate([1, 1, 2], 10):
        proof(tmp_path, pr, issue, RACE * 2)
    proof(tmp_path, 13, 3, RACE.replace("| 0 |", "| 1 |"))
    assert "race checks" not in synthesize(extract(tmp_path / "proofs"))
    proof(tmp_path, 14, 3, RACE)
    report = synthesize(extract(tmp_path / "proofs"))
    assert "race checks (3 issues)" in report
    assert report.count("[#1]") == 1
    assert "[#3](../proofs/pr-14/PROOF.md#L4)" in report
    assert "Regression idea" in report


# spec: S147-4
def test_refresh(tmp_path):
    target = tmp_path / "diary"
    target.mkdir()
    for i in (1, 2):
        proof(tmp_path, i, i, "Go counts include subtests from a separate JSON run.")
    rebuild(tmp_path)
    before = {p: p.read_bytes() for p in target.iterdir()}
    rebuild(tmp_path)
    assert before == {p: p.read_bytes() for p in target.iterdir()}
    proof(tmp_path, 3, 3, "Go JSON rerun includes subtests.")
    rebuild(tmp_path)
    assert len(json.loads((target / "tasks.json").read_text())) == 3
    assert "Separate JSON counts (3 issues)" in (target / "lessons.md").read_text()
