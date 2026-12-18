"""Tests scripts/flow_baseline.py (spec: docs/specs/72-subagent-baseline.md). Fixtures only, no network."""

from __future__ import annotations

import copy
import importlib.util
import json
import re
import sys
from pathlib import Path

_SCRIPT = Path(__file__).resolve().parents[2] / "scripts" / "flow_baseline.py"
_spec = importlib.util.spec_from_file_location("flow_baseline", _SCRIPT)
assert _spec and _spec.loader
fb = importlib.util.module_from_spec(_spec)
sys.modules["flow_baseline"] = fb
_spec.loader.exec_module(fb)

SANITIZER = Path(__file__).resolve().parents[2] / "scripts" / "sanitize_proof.py"


def pr(number: int = 1, **kw):
    base = {
        "number": number, "title": f"PR {number}",
        "created_at": "2026-12-13T10:00:00Z", "merged_at": "2026-12-13T13:00:00Z",
        "issues": [{"number": 9, "created_at": "2026-12-13T09:00:00Z", "closed_at": "2026-12-13T13:30:00Z"}],
        "comments": [], "commit_times": ["2026-12-13T10:00:00Z"], "has_proof": True, "spec_scenarios": 4,
    }
    base.update(kw)
    return base


def snap(*prs):
    return {"schema": fb.SCHEMA, "repo": "o/r", "fetched_at": "2026-12-14T00:00:00Z", "since": 1,
            "prs": list(prs), "epic": {"number": 49, "sub_issues": [{"number": 2, "state": "CLOSED"}]}}


def test_per_pr_metrics():  # spec: S72-1
    p = pr(
        comments=[{"at": "2026-12-13T11:00:00Z", "role": "owner", "kind": "changes_requested"},
                  {"at": "2026-12-13T12:00:00Z", "role": "owner", "kind": "changes_requested"}],
        commit_times=["2026-12-13T10:30:00Z", "2026-12-13T11:30:00Z", "2026-12-13T12:30:00Z"],
    )
    row = fb.build_report(snap(p))["prs"][0]
    assert row["wall_clock_hours"] == 3.0
    assert row["review_rounds"] == 2 and row["sent_back"] is True
    assert row["commits_after_first_review"] == 2
    assert row["has_proof"] is True and row["spec_scenarios"] == 4
    assert row["issue_cycle_hours"] == 4.5


def test_output_is_deterministic():  # spec: S72-2
    a, b = snap(pr(2), pr(1)), snap(pr(1), pr(2))
    outs = [(fb.render_json(fb.build_report(s)), fb.render_md(fb.build_report(s))) for s in (a, a, b)]
    assert outs[0] == outs[1] == outs[2]
    assert [r["number"] for r in fb.build_report(a)["prs"]] == [1, 2]
    assert "2026-12-14T00:00:00Z" in outs[0][1]


def test_pr_without_proof_is_flagged_not_dropped():  # spec: S72-3
    rep = fb.build_report(snap(pr(1), pr(2, has_proof=False)))
    rows = {r["number"]: r for r in rep["prs"]}
    assert set(rows) == {1, 2}
    assert rows[2]["has_proof"] is False and rows[2]["flags"] == ["no-proof"]
    assert rows[1]["flags"] == []
    assert rep["aggregate"]["prs_without_proof"] == 1
    assert rep["aggregate"]["wall_clock_hours"]["n"] == 2


def test_unavailable_metrics_are_null_with_reason():  # spec: S72-4
    p = pr(spec_scenarios=None, issues=[{"number": 9, "created_at": "x", "closed_at": None}])
    rep = fb.build_report(snap(p, pr(2)))
    row = rep["prs"][0]
    assert row["cost_usd"] is None and "not recorded" in row["nulls"]["cost_usd"]
    assert row["commits_after_first_review"] is None and "no review" in row["nulls"]["commits_after_first_review"]
    assert row["spec_scenarios"] is None and "no spec" in row["nulls"]["spec_scenarios"]
    assert row["issue_cycle_hours"] is None and "not closed" in row["nulls"]["issue_cycle_hours"]
    agg = rep["aggregate"]
    assert agg["spec_scenarios"]["n"] == 1 and agg["issue_cycle_hours"]["n"] == 1
    assert agg["cost_usd"]["median"] is None and agg["cost_usd"]["reason"]
    # a spec with no scenario headings is null, not a guessed zero
    zero = fb.build_report(snap(pr(3, spec_scenarios=0)))["prs"][0]
    assert zero["spec_scenarios"] is None and "scenario headings" in zero["nulls"]["spec_scenarios"]


def test_no_secrets_or_personal_data():  # spec: S72-5
    token = "gh" + "p_" + "a1B2c3D4e5F6g7H8i9J0k1L2m3N4"
    email = "someone" + "@" + "example.com"
    login = "octo-person"
    raw = {
        "pr": {"number": 7, "title": f"fix {token} for {email}", "createdAt": "2026-12-13T10:00:00Z",
               "mergedAt": "2026-12-13T11:00:00Z", "closingIssuesReferences": [], "mergeCommit": {"oid": "abc"},
               "files": [{"path": "docs/proofs/pr-7/PROOF.md"}],
               "commits": [{"committedDate": "2026-12-13T10:00:00Z", "messageHeadline": email}],
               "comments": [{"author": {"login": login}, "createdAt": "2026-12-13T10:30:00Z",
                             "body": f"**Review: changes requested** {token} {email}"},
                            {"author": {"login": "owner-x"}, "createdAt": "2026-12-13T10:40:00Z", "body": "hi"}]},
    }

    def run(args):
        if args[:2] == ["pr", "list"]:
            return json.dumps([{"number": 7}])
        if args[:2] == ["pr", "view"]:
            return json.dumps(raw["pr"])
        raise AssertionError(args)

    s = fb.build_snapshot(run, "owner-x/r", 1, "2026-12-14T00:00:00Z", epic=None)
    text = fb.render_json(s) + fb.render_json(fb.build_report(s)) + fb.render_md(fb.build_report(s))
    for secret in (token, email, login, "changes requested} "):
        assert secret not in text
    assert {c["role"] for c in s["prs"][0]["comments"]} == {"agent", "owner"}
    assert "body" not in json.dumps(s)
    assert "[redacted]" in s["prs"][0]["title"]


def test_aggregates_median_p90():  # spec: S72-6
    rows = [{"wall_clock_hours": v} for v in (1, 2, 3, 4, 10, None)]
    vals = [r["wall_clock_hours"] for r in rows if r["wall_clock_hours"] is not None]
    assert fb.median(vals) == 3 and fb.pct(vals, 0.9) == 10
    assert fb.median([1, 2, 3, 4]) == 2.5
    assert fb.median([]) is None and fb.pct([], 0.9) is None
    agg = fb.aggregate([fb.pr_metrics(pr(i)) for i in (1, 2)])
    assert agg["wall_clock_hours"] == {"n": 2, "median": 3.0, "p90": 3.0}


def test_review_rounds_count_only_changes_requested():  # spec: S72-7
    sent = pr(1, comments=[{"at": "2026-12-13T11:00:00Z", "role": "owner", "kind": "changes_requested"},
                           {"at": "2026-12-13T12:00:00Z", "role": "owner", "kind": "review"},
                           {"at": "2026-12-13T12:30:00Z", "role": "owner", "kind": "other"}])
    clean = pr(2, comments=[{"at": "2026-12-13T12:00:00Z", "role": "owner", "kind": "review"}])
    rep = fb.build_report(snap(sent, clean))
    assert [r["review_rounds"] for r in rep["prs"]] == [1, 0]
    assert [r["sent_back"] for r in rep["prs"]] == [True, False]
    assert rep["aggregate"]["send_back_rate"] == 0.5
    assert fb._kind("**Review: changes requested**\nx") == "changes_requested"
    assert fb._kind("**Reviewed and merged** x") == "review"
    assert fb._kind("**Proof of work** x") == "other"


def test_fetch_uses_gh_only_and_counts_scenarios():  # spec: S72-8
    calls: list[list[str]] = []
    spec_text = "# Spec\n### S5-1: a\n- x\n### S5-2: b\n## Non\n### not a scenario\n"

    def run(args):
        calls.append(args)
        if args[:2] == ["pr", "list"]:
            return json.dumps([{"number": 3}, {"number": 10}, {"number": 11}])
        if args[:2] == ["pr", "view"]:
            return json.dumps({"number": int(args[2]), "title": "t", "createdAt": "2026-12-13T10:00:00Z",
                               "mergedAt": "2026-12-13T11:00:00Z", "mergeCommit": {"oid": "deadbeef"},
                               "closingIssuesReferences": [{"number": 5}], "comments": [], "commits": [],
                               "files": [{"path": "docs/specs/5-x.md"}]})
        if args[:2] == ["issue", "view"]:
            if args[2] == "49":
                return json.dumps({"state": "OPEN", "subIssues": {"nodes": [{"number": 5, "state": "CLOSED"}]}})
            return json.dumps({"createdAt": "2026-12-13T09:00:00Z", "closedAt": "2026-12-13T12:00:00Z", "state": "CLOSED"})
        if args[0] == "api":
            assert "ref=deadbeef" in args[-1]
            return spec_text
        raise AssertionError(args)

    s = fb.build_snapshot(run, "o/r", 10, "2026-12-14T00:00:00Z")
    assert [p["number"] for p in s["prs"]] == [10, 11]
    assert s["prs"][0]["spec_scenarios"] == 2
    assert s["prs"][0]["has_proof"] is False
    assert s["epic"]["sub_issues"] == [{"number": 5, "state": "CLOSED"}]
    assert {c[0] for c in calls} <= {"pr", "issue", "api"}
    assert sum(1 for c in calls if c[:2] == ["issue", "view"] and c[2] == "5") == 1  # issue cached


def test_cli_from_snapshot_roundtrip_and_sanitizer(tmp_path: Path, capsys):  # spec: S72-5
    src = tmp_path / "snap.json"
    src.write_text(json.dumps(snap(pr(1), pr(2, has_proof=False))), encoding="utf-8")
    out = tmp_path / "out"
    out.mkdir()
    rc = fb.main(["--from", str(src), "--json-out", str(out / "b.json"), "--md-out", str(out / "b.md"),
                  "--snapshot-out", str(out / "s.json")])
    assert rc == 0
    again = copy.deepcopy(json.loads((out / "b.json").read_text()))
    assert again["aggregate"]["prs"] == 2
    # The path guard only accepts dirs under the script's own repo, so run a copy inside a temp repo layout.
    script = tmp_path / "repo" / "scripts" / "sanitize_proof.py"
    script.parent.mkdir(parents=True)
    script.write_text(SANITIZER.read_text(encoding="utf-8"), encoding="utf-8")
    proof_dir = tmp_path / "repo" / "docs" / "proofs" / "pr-1"
    proof_dir.mkdir(parents=True)
    for f in out.iterdir():
        (proof_dir / f.name).write_bytes(f.read_bytes())
    spec = importlib.util.spec_from_file_location("sanitize_proof", script)
    assert spec and spec.loader
    sp = importlib.util.module_from_spec(spec)
    sys.modules["sanitize_proof"] = sp
    spec.loader.exec_module(sp)
    assert sp.main(["--check", str(proof_dir)]) == 0
    bad = tmp_path / "bad.json"
    bad.write_text('{"schema": "nope"}', encoding="utf-8")
    assert fb.main(["--from", str(bad)]) == 1
    assert re.search(r"unsupported snapshot schema", capsys.readouterr().err)
